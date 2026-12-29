package memory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNoSession means there is nothing to resume yet.
var ErrNoSession = errors.New("нет сохранённых сессий")

type Memory struct {
	db *sql.DB
}

type Session struct {
	ID           string
	StartedAt    time.Time
	EndedAt      *time.Time
	Backend      string
	Model        string
	ToolCalls    int
	TokensIn     int
	TokensOut    int
	MessageCount int
}

type ConvMessage struct {
	ID        int64
	SessionID string
	Role      string
	Content   string
	Timestamp time.Time
}

type Fact struct {
	ID        int64
	SessionID string
	Content   string
	CreatedAt time.Time
}

func Open(dbPath string) (*Memory, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// Single connection + WAL + busy_timeout prevents SQLITE_BUSY when
	// multiple goroutines or `allan` + `allan serve` touch memory.db at once.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	for _, pragma := range []string{
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA synchronous = NORMAL`,
	} {
		_, _ = db.Exec(pragma)
	}
	m := &Memory{db: db}
	if err := m.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return m, nil
}

func (m *Memory) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			started_at DATETIME,
			ended_at DATETIME,
			backend TEXT,
			model TEXT,
			tool_calls INTEGER DEFAULT 0,
			tokens_in INTEGER DEFAULT 0,
			tokens_out INTEGER DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS conversations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT,
			role TEXT,
			content TEXT,
			timestamp DATETIME
		)`,
		`CREATE INDEX IF NOT EXISTS idx_conversations_session ON conversations(session_id)`,
		`CREATE TABLE IF NOT EXISTS skills (
			id TEXT PRIMARY KEY,
			name TEXT,
			description TEXT,
			trigger TEXT,
			solution TEXT,
			tool_sequence TEXT,
			created_at DATETIME,
			used_count INTEGER DEFAULT 0,
			avg_tokens_saved INTEGER DEFAULT 0,
			embedding BLOB
		)`,
		`CREATE TABLE IF NOT EXISTS facts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT,
			content TEXT,
			created_at DATETIME
		)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS facts_fts USING fts5(content, content='facts', content_rowid='id')`,
	}
	for _, s := range stmts {
		if _, err := m.db.Exec(s); err != nil {
			return fmt.Errorf("migrate: %w (stmt: %s)", err, s)
		}
	}
	return nil
}

func (m *Memory) Close() error { return m.db.Close() }

func (m *Memory) DB() *sql.DB { return m.db }

func (m *Memory) StartSession(ctx context.Context, s *Session) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO sessions (id, started_at, backend, model) VALUES (?, ?, ?, ?)`,
		s.ID, s.StartedAt, s.Backend, s.Model)
	return err
}

// DeleteSessionIfEmpty removes a newly started session that has no messages yet
// (for example right before switching to a resumed session).
func (m *Memory) DeleteSessionIfEmpty(ctx context.Context, id string) error {
	_, err := m.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE id = ? AND NOT EXISTS (SELECT 1 FROM conversations WHERE session_id = ?)`,
		id, id)
	return err
}

// ReopenSession continues a session under its own id, so a resumed
// conversation appends to the same history instead of forking a new one.
func (m *Memory) ReopenSession(ctx context.Context, id string, at time.Time, backend, model string) error {
	_, err := m.db.ExecContext(ctx,
		`UPDATE sessions SET started_at = ?, ended_at = NULL, backend = ?, model = ? WHERE id = ?`,
		at, backend, model, id)
	return err
}

// LastSessionID returns the most recent session that has at least one saved
// message (including sessions interrupted by a crash/SIGKILL where ended_at is NULL).
func (m *Memory) LastSessionID(ctx context.Context) (string, error) {
	var id string
	err := m.db.QueryRowContext(ctx, `
		SELECT s.id
		FROM sessions s
		WHERE EXISTS (SELECT 1 FROM conversations c WHERE c.session_id = s.id)
		ORDER BY (SELECT MAX(c.id) FROM conversations c WHERE c.session_id = s.id) DESC, s.started_at DESC
		LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoSession
	}
	return id, err
}

// ResolveSessionID resolves a full session id or a unique id prefix (e.g. first 8 chars).
func (m *Memory) ResolveSessionID(ctx context.Context, idOrPrefix string) (string, error) {
	idOrPrefix = strings.TrimSpace(idOrPrefix)
	if idOrPrefix == "" {
		return "", ErrNoSession
	}
	var exact string
	err := m.db.QueryRowContext(ctx, `SELECT id FROM sessions WHERE id = ?`, idOrPrefix).Scan(&exact)
	if err == nil {
		return exact, nil
	}
	rows, err := m.db.QueryContext(ctx, `SELECT id FROM sessions WHERE id LIKE ? ORDER BY started_at DESC LIMIT 2`, idOrPrefix+"%")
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
		return "", fmt.Errorf("сессия не найдена: %s", idOrPrefix)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("префикс %s подходит к нескольким сессиям, укажите длиннее", idOrPrefix)
	}
}

// SessionIDs lists recent non-empty sessions (newest activity first), including
// sessions that were not cleanly closed.
func (m *Memory) SessionIDs(ctx context.Context, n int) ([]Session, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT s.id, s.started_at, s.ended_at, s.backend, s.model, s.tool_calls, s.tokens_in, s.tokens_out,
		       (SELECT COUNT(*) FROM conversations c WHERE c.session_id = s.id) AS msg_count
		FROM sessions s
		WHERE EXISTS (SELECT 1 FROM conversations c WHERE c.session_id = s.id)
		ORDER BY (SELECT MAX(c.id) FROM conversations c WHERE c.session_id = s.id) DESC, s.started_at DESC
		LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.StartedAt, &s.EndedAt, &s.Backend, &s.Model,
			&s.ToolCalls, &s.TokensIn, &s.TokensOut, &s.MessageCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (m *Memory) EndSession(ctx context.Context, s *Session) error {
	now := time.Now()
	s.EndedAt = &now
	_, err := m.db.ExecContext(ctx,
		`UPDATE sessions SET ended_at = ?, tool_calls = ?, tokens_in = ?, tokens_out = ? WHERE id = ?`,
		now, s.ToolCalls, s.TokensIn, s.TokensOut, s.ID)
	return err
}

func (m *Memory) AppendMessage(ctx context.Context, sessionID, role, content string) error {
	_, err := m.db.ExecContext(ctx,
		`INSERT INTO conversations (session_id, role, content, timestamp) VALUES (?, ?, ?, ?)`,
		sessionID, role, content, time.Now())
	return err
}

func (m *Memory) LastSessionMessages(ctx context.Context, n int) ([]ConvMessage, error) {
	sid, err := m.LastSessionID(ctx)
	if err != nil {
		if errors.Is(err, ErrNoSession) {
			return nil, nil
		}
		return nil, err
	}
	return m.SessionMessages(ctx, sid, n)
}

// SessionMessages returns the last n messages of one concrete session, oldest
// first. The remote client uses it to redraw a conversation it left earlier.
func (m *Memory) SessionMessages(ctx context.Context, sessionID string, n int) ([]ConvMessage, error) {
	rows, err := m.db.QueryContext(ctx,
		`SELECT id, session_id, role, content, timestamp FROM conversations WHERE session_id = ? ORDER BY id DESC LIMIT ?`,
		sessionID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConvMessage
	for rows.Next() {
		var cm ConvMessage
		if err := rows.Scan(&cm.ID, &cm.SessionID, &cm.Role, &cm.Content, &cm.Timestamp); err != nil {
			return nil, err
		}
		out = append(out, cm)
	}
	// Reverse to chronological order
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (m *Memory) AddFact(ctx context.Context, sessionID, content string) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return errors.New("пустой факт")
	}
	res, err := m.db.ExecContext(ctx,
		`INSERT INTO facts (session_id, content, created_at) VALUES (?, ?, ?)`,
		sessionID, content, time.Now())
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	_, err = m.db.ExecContext(ctx,
		`INSERT INTO facts_fts (rowid, content) VALUES (?, ?)`, id, content)
	return err
}

// ListFacts returns the newest stored facts.
func (m *Memory) ListFacts(ctx context.Context, limit int) ([]Fact, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := m.db.QueryContext(ctx,
		`SELECT id, session_id, content, created_at FROM facts ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Fact
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.SessionID, &f.Content, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteFact removes a fact from both facts and its FTS5 index.
func (m *Memory) DeleteFact(ctx context.Context, id int64) error {
	var content string
	if err := m.db.QueryRowContext(ctx, `SELECT content FROM facts WHERE id = ?`, id).Scan(&content); err != nil {
		return err
	}
	_, _ = m.db.ExecContext(ctx, `INSERT INTO facts_fts(facts_fts, rowid, content) VALUES('delete', ?, ?)`, id, content)
	_, err := m.db.ExecContext(ctx, `DELETE FROM facts WHERE id = ?`, id)
	return err
}

// ftsQuery turns arbitrary user text into a safe FTS5 OR query over tokens.
func ftsQuery(raw string) string {
	fields := strings.Fields(raw)
	terms := make([]string, 0, len(fields))
	for _, w := range fields {
		w = strings.Trim(w, `"'.,:;!?()[]{}<>/*+-`)
		if len([]rune(w)) < 2 {
			continue
		}
		w = strings.ReplaceAll(w, `"`, `""`)
		terms = append(terms, `"`+w+`"`)
		if len(terms) >= 8 {
			break
		}
	}
	return strings.Join(terms, " OR ")
}

func (m *Memory) SearchFacts(ctx context.Context, query string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 5
	}
	var rows *sql.Rows
	var err error
	if q := ftsQuery(query); q != "" {
		rows, err = m.db.QueryContext(ctx,
			`SELECT content FROM facts_fts WHERE facts_fts MATCH ? ORDER BY bm25(facts_fts) LIMIT ?`,
			q, limit)
	}
	if rows == nil || err != nil {
		rows, err = m.db.QueryContext(ctx,
			`SELECT content FROM facts WHERE content LIKE ? ORDER BY id DESC LIMIT ?`,
			"%"+strings.TrimSpace(query)+"%", limit)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// FactCount returns total stored facts (for /memory status).
func (m *Memory) FactCount(ctx context.Context) int {
	var n int
	_ = m.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM facts`).Scan(&n)
	return n
}

// SessionCount returns total non-empty sessions (for /memory status).
func (m *Memory) SessionCount(ctx context.Context) int {
	var n int
	_ = m.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions s WHERE EXISTS (SELECT 1 FROM conversations c WHERE c.session_id = s.id)`).Scan(&n)
	return n
}
