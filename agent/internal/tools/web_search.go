package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/keytron/allan/agent/config"
	"github.com/keytron/allan/agent/internal/backend"
)

// WebEngines are the engines the KEYTRON Prime search endpoint knows:
// searxng and ygg are free (own server / own network), brave bills per
// request after the free credit, both and all combine, auto picks Brave when
// the account has a Brave key and SearXNG otherwise.
var WebEngines = []string{"searxng", "brave", "both", "ygg", "all", "auto"}

// WebSearchTool looks things up on the internet through the KEYTRON Prime
// gateway (POST <base>/search). The gateway fronts the user's own SearXNG and,
// when the account has a Brave key, Brave Search.
type WebSearchTool struct {
	BaseURL string
	APIKey  string
	// Engine is the default engine; Limit is the default number of results.
	Engine string
	Limit  int
	Client *http.Client
}

// NormalizeWebEngine lowercases an engine name and maps an empty one to the
// default; an unknown name comes back as "".
func NormalizeWebEngine(e string) string {
	e = strings.ToLower(strings.TrimSpace(e))
	if e == "" {
		return config.DefaultWebEngine
	}
	for _, w := range WebEngines {
		if w == e {
			return e
		}
	}
	return ""
}

// WebEngineAllowed reports whether a model may switch to the requested engine
// on a single call: the free ones are always fine, the paid ones only when
// the user made one of them the default.
func WebEngineAllowed(requested, configured string) bool {
	requested = strings.ToLower(strings.TrimSpace(requested))
	if NormalizeWebEngine(requested) != requested || requested == "" {
		return false
	}
	switch configured {
	case requested, "brave", "both", "all", "auto":
		return true
	}
	return requested == "searxng" || requested == "ygg"
}

// NewWebSearchTool builds the tool for a gateway base URL and key.
func NewWebSearchTool(baseURL, apiKey, engine string, limit int) *WebSearchTool {
	if e := NormalizeWebEngine(engine); e != "" {
		engine = e
	} else {
		engine = config.DefaultWebEngine
	}
	if limit <= 0 {
		limit = config.DefaultWebLimit
	}
	if limit > 20 {
		limit = 20
	}
	return &WebSearchTool{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		Engine:  engine,
		Limit:   limit,
		Client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// NewWebSearchFromConfig returns the web_search tool as the config wants it,
// or nil when it cannot work here: switched off, or no keytron key to reach
// the gateway with.
func NewWebSearchFromConfig(cfg *config.Config) *WebSearchTool {
	if cfg == nil || cfg.Tools.Web.Disabled {
		return nil
	}
	return NewWebSearchFromKey(cfg)
}

// NewWebSearchFromKey is NewWebSearchFromConfig for an explicit request such
// as "/web <query>", which runs even when the automatic tool is off.
func NewWebSearchFromKey(cfg *config.Config) *WebSearchTool {
	if cfg == nil {
		return nil
	}
	p := cfg.Providers["keytron"]
	if p.APIKey == "" {
		return nil
	}
	base := p.BaseURL
	if base == "" {
		base = config.KeytronGateway
	}
	return NewWebSearchTool(base, p.APIKey, cfg.Tools.Web.Engine, cfg.Tools.Web.Limit)
}

func (t *WebSearchTool) Name() string { return "web_search" }

func (t *WebSearchTool) Description() string {
	return "Search the web for current information: news, documentation, new versions, prices, " +
		"anything past your training data or specific to this machine. Input: a short search query; " +
		"pick the language that best matches the topic. Returns numbered results [1], [2]… with title, " +
		"snippet and URL — cite them by number. Optional engine: searxng (free), ygg (free), brave, both, all; " +
		"stick to the default unless it returned nothing. Do not search for what you already know reliably."
}

func (t *WebSearchTool) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Search query, a few words",
			},
			"engine": map[string]any{
				"type":        "string",
				"enum":        WebEngines,
				"description": "Optional search engine; omit for the default",
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "Optional number of results (1..20)",
			},
		},
		"required": []string{"query"},
	}
}

// WebResult is one hit; Source says where it came from (web, brave, ygg).
type WebResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Source  string `json:"source"`
}

// WebSearchResponse is what the gateway answers.
type WebSearchResponse struct {
	Engines        []string    `json:"engines"`
	Results        []WebResult `json:"results"`
	Errors         []string    `json:"errors"`
	BraveConnected bool        `json:"brave_connected"`
}

func (t *WebSearchTool) Run(ctx context.Context, params map[string]any) (string, error) {
	query := strings.TrimSpace(stringParam(params, "query"))
	if query == "" {
		return "", errors.New("query is required")
	}
	if r := []rune(query); len(r) > 300 {
		query = string(r[:300])
	}
	engine := t.Engine
	if e := strings.ToLower(strings.TrimSpace(stringParam(params, "engine"))); e != "" && WebEngineAllowed(e, t.Engine) {
		engine = e
	}
	limit := t.Limit
	if v, ok := intParam(params, "limit"); ok && v > 0 {
		limit = v
	}
	if limit > 20 {
		limit = 20
	}
	res, err := t.Search(ctx, query, engine, limit)
	if err != nil {
		return "", err
	}
	return FormatWebResults(query, engine, res, time.Now()), nil
}

// Search performs one request to the gateway.
func (t *WebSearchTool) Search(ctx context.Context, query, engine string, limit int) (*WebSearchResponse, error) {
	if t.APIKey == "" {
		return nil, errors.New("нужен ключ KEYTRON Prime: allan connect или allan key set keytron")
	}
	body, err := json.Marshal(map[string]any{"query": query, "engine": engine, "limit": limit})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", t.BaseURL+"/search", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.APIKey)
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, backend.APIError("web search", resp.StatusCode, data)
	}
	var out WebSearchResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("web search: unexpected answer from the gateway: %s", clipRunes(string(data), 200))
	}
	clean := out.Results[:0]
	seen := map[string]bool{}
	for _, r := range out.Results {
		if r.URL == "" || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		clean = append(clean, r)
	}
	out.Results = clean
	if len(out.Results) == 0 && len(out.Errors) > 0 {
		return &out, fmt.Errorf("web search (%s): %s", engine, strings.Join(out.Errors, "; "))
	}
	return &out, nil
}

// FormatWebResults renders results for the model: a header line, then two
// lines per source so the answer can cite [n].
func FormatWebResults(query, engine string, res *WebSearchResponse, now time.Time) string {
	var b strings.Builder
	engines := strings.Join(res.Engines, "+")
	if engines == "" {
		engines = engine
	}
	fmt.Fprintf(&b, "Веб-поиск: «%s» · %s · %s\n", query, engines, now.Format("02.01.2006"))
	if len(res.Results) == 0 {
		b.WriteString("Ничего не найдено. Переформулируй запрос: короче, другими словами или на языке источника.\n")
		return b.String()
	}
	for i, r := range res.Results {
		fmt.Fprintf(&b, "[%d] %s\n    %s\n", i+1, clipRunes(titleOrHost(r), 500), r.URL)
	}
	return b.String()
}

// WebSearchFailedNote is what the model gets instead when the search failed.
func WebSearchFailedNote(err error) string {
	return "[Веб-поиск не удался: " + err.Error() + " Отвечай по своим знаниям и скажи, что поиск был недоступен.]"
}

// WebSearchNote wraps search results as the note the model receives before
// answering a "/web <query>" request.
func WebSearchNote(out string) string {
	return "[Веб-поиск по твоему запросу уже выполнен — результаты ниже. Опирайся на них и ссылайся на источники номерами [1], [2]. " +
		"Если их мало или они не по теме, уточни запрос инструментом web_search.]\n\n" + out
}

func titleOrHost(r WebResult) string {
	title := clipLine(r.Title)
	if title == "" {
		title = r.URL
	}
	if s := clipLine(r.Snippet); s != "" && !strings.Contains(title, s) {
		return title + " · " + s
	}
	return title
}

func clipLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func stringParam(params map[string]any, key string) string {
	switch v := params[key].(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	}
	return ""
}

func intParam(params map[string]any, key string) (int, bool) {
	switch v := params[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil
	}
	return 0, false
}
