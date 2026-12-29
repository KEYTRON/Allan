package skills

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/keytron/allan/agent/internal/vector"
)

type Skill struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Trigger        string    `json:"trigger"`
	Solution       string    `json:"solution"`
	ToolSequence   []string  `json:"tool_sequence"`
	CreatedAt      time.Time `json:"created_at"`
	UsedCount      int       `json:"used_count"`
	AvgTokensSaved int       `json:"avg_tokens_saved"`
}

type Engine struct {
	db      *sql.DB
	vec     vector.Store
	colName string
}

func NewEngine(db *sql.DB, vec vector.Store) *Engine {
	return &Engine{db: db, vec: vec, colName: "skills"}
}

func (e *Engine) Save(ctx context.Context, s *Skill) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now()
	}
	seq, _ := json.Marshal(s.ToolSequence)
	_, err := e.db.ExecContext(ctx,
		`INSERT INTO skills (id, name, description, trigger, solution, tool_sequence, created_at, used_count, avg_tokens_saved) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.Name, s.Description, s.Trigger, s.Solution, string(seq), s.CreatedAt, s.UsedCount, s.AvgTokensSaved)
	if err != nil {
		return err
	}
	if e.vec != nil && e.vec.Healthy(ctx) {
		text := s.Name + "\n" + s.Description + "\n" + s.Trigger + "\n" + s.Solution
		_ = e.vec.Add(ctx, e.colName, s.ID, text, map[string]any{
			"name":        s.Name,
			"description": s.Description,
		})
	}
	return nil
}

func (e *Engine) List(ctx context.Context) ([]*Skill, error) {
	rows, err := e.db.QueryContext(ctx,
		`SELECT id, name, description, trigger, solution, tool_sequence, created_at, used_count, avg_tokens_saved FROM skills ORDER BY used_count DESC, created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Skill
	for rows.Next() {
		s := &Skill{}
		var seq string
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.Trigger, &s.Solution, &seq, &s.CreatedAt, &s.UsedCount, &s.AvgTokensSaved); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(seq), &s.ToolSequence)
		out = append(out, s)
	}
	return out, nil
}

// resolveID accepts either a full UUID or a unique prefix (like the 8-char id shown by /skills).
func (e *Engine) resolveID(ctx context.Context, idOrPrefix string) (string, error) {
	idOrPrefix = strings.TrimSpace(idOrPrefix)
	var exact string
	if err := e.db.QueryRowContext(ctx, `SELECT id FROM skills WHERE id = ?`, idOrPrefix).Scan(&exact); err == nil {
		return exact, nil
	}
	rows, err := e.db.QueryContext(ctx, `SELECT id FROM skills WHERE id LIKE ? LIMIT 2`, idOrPrefix+"%")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var matches []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			matches = append(matches, id)
		}
	}
	switch len(matches) {
	case 0:
		return "", sql.ErrNoRows
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("префикс %s подходит к нескольким навыкам", idOrPrefix)
	}
}

func (e *Engine) Get(ctx context.Context, id string) (*Skill, error) {
	fullID, err := e.resolveID(ctx, id)
	if err != nil {
		return nil, err
	}
	row := e.db.QueryRowContext(ctx,
		`SELECT id, name, description, trigger, solution, tool_sequence, created_at, used_count, avg_tokens_saved FROM skills WHERE id = ?`, fullID)
	s := &Skill{}
	var seq string
	if err := row.Scan(&s.ID, &s.Name, &s.Description, &s.Trigger, &s.Solution, &seq, &s.CreatedAt, &s.UsedCount, &s.AvgTokensSaved); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(seq), &s.ToolSequence)
	return s, nil
}

func (e *Engine) Delete(ctx context.Context, id string) error {
	fullID, err := e.resolveID(ctx, id)
	if err != nil {
		return err
	}
	_, err = e.db.ExecContext(ctx, `DELETE FROM skills WHERE id = ?`, fullID)
	if err != nil {
		return err
	}
	if e.vec != nil && e.vec.Healthy(ctx) {
		_ = e.vec.Delete(ctx, e.colName, fullID)
	}
	return nil
}

func (e *Engine) Search(ctx context.Context, query string, topK int, threshold float32) ([]*Skill, error) {
	if e.vec != nil && e.vec.Healthy(ctx) {
		results, err := e.vec.Query(ctx, e.colName, query, topK)
		if err == nil {
			var out []*Skill
			for _, r := range results {
				if r.Score < threshold {
					continue
				}
				s, err := e.Get(ctx, r.ID)
				if err != nil {
					continue
				}
				out = append(out, s)
			}
			return out, nil
		}
	}
	// Fallback: keyword match against trigger/description
	return e.keywordSearch(ctx, query, topK)
}

func (e *Engine) keywordSearch(ctx context.Context, query string, limit int) ([]*Skill, error) {
	all, err := e.List(ctx)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	rawWords := strings.Fields(strings.ToLower(query))
	words := make([]string, 0, len(rawWords))
	for _, w := range rawWords {
		w = strings.Trim(w, `"'.,:;!?()[]{}<>/*+-`)
		if len([]rune(w)) >= 3 {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		q := strings.ToLower(strings.TrimSpace(query))
		if q == "" {
			return nil, nil
		}
		words = []string{q}
	}
	type scored struct {
		skill *Skill
		hits  int
	}
	var hits []scored
	for _, s := range all {
		hay := strings.ToLower(s.Name + " " + s.Trigger + " " + s.Description)
		score := 0
		for _, w := range words {
			if strings.Contains(hay, w) {
				score++
			}
		}
		if score > 0 {
			hits = append(hits, scored{skill: s, hits: score})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].hits != hits[j].hits {
			return hits[i].hits > hits[j].hits
		}
		return hits[i].skill.UsedCount > hits[j].skill.UsedCount
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]*Skill, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.skill)
	}
	return out, nil
}

func (e *Engine) IncUsed(ctx context.Context, id string, tokensSaved int) error {
	_, err := e.db.ExecContext(ctx,
		`UPDATE skills SET used_count = used_count + 1, avg_tokens_saved = (avg_tokens_saved * used_count + ?) / (used_count + 1) WHERE id = ?`,
		tokensSaved, id)
	return err
}

func (e *Engine) Export(ctx context.Context) (string, error) {
	skills, err := e.List(ctx)
	if err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(skills, "", "  ")
	if err != nil {
		return "", err
	}
	return string(out), nil
}
