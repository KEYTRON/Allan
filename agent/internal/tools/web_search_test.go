package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keytron/allan/agent/config"
)

type searchServer struct {
	reqs []map[string]any
	auth []string
	resp string
	code int
}

func newSearchServer(t *testing.T, s *searchServer) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/search" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(raw, &body)
		s.reqs = append(s.reqs, body)
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		code := s.code
		if code == 0 {
			code = http.StatusOK
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, s.resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

const sampleResults = `{"object":"search","query":"go 1.26","engines":["searxng"],"results":[` +
	`{"title":"Go 1.26 Release Notes","url":"https://go.dev/doc/go1.26","snippet":"Go 1.26 introduces\n a new simd package.","source":"web"},` +
	`{"title":"Same URL again","url":"https://go.dev/doc/go1.26","snippet":"duplicate","source":"web"},` +
	`{"title":"Release History","url":"https://go.dev/doc/devel/release","snippet":"26.8 was released 2026-09-01","source":"web"}],"errors":[],"brave_connected":true}`

func TestWebSearchSendsAGatewayRequestAndFormatsSources(t *testing.T) {
	s := &searchServer{resp: sampleResults}
	srv := newSearchServer(t, s)
	tool := NewWebSearchTool(srv.URL+"/", "kp-test", "", 0)

	out, err := tool.Run(context.Background(), map[string]any{"query": "  go 1.26  "})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(s.reqs) != 1 {
		t.Fatalf("requests = %d", len(s.reqs))
	}
	req := s.reqs[0]
	if req["query"] != "go 1.26" || req["engine"] != "searxng" || req["limit"] != float64(config.DefaultWebLimit) {
		t.Fatalf("gateway body = %+v", req)
	}
	if s.auth[0] != "Bearer kp-test" {
		t.Fatalf("auth = %q", s.auth[0])
	}
	if !strings.Contains(out, "Веб-поиск: «go 1.26» · searxng · "+time.Now().Format("02.01.2006")) {
		t.Fatalf("header missing:\n%s", out)
	}
	for _, want := range []string{
		"[1] Go 1.26 Release Notes · Go 1.26 introduces a new simd package.\n    https://go.dev/doc/go1.26",
		"[2] Release History · 26.8 was released 2026-09-01\n    https://go.dev/doc/devel/release",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Same URL again") {
		t.Fatalf("duplicated URL was not dropped:\n%s", out)
	}
	if strings.Contains(out, "\n    https://go.dev/doc/devel/release\n    ") {
		t.Fatalf("snippet must stay on the title line:\n%s", out)
	}
}

func TestWebSearchPaidEnginesNeedTheUsersBlessing(t *testing.T) {
	cases := []struct {
		configured, asked, want string
	}{
		{"searxng", "brave", "searxng"},
		{"searxng", "both", "searxng"},
		{"searxng", "all", "searxng"},
		{"searxng", "ygg", "ygg"},
		{"searxng", "SEARXNG", "searxng"},
		{"brave", "brave", "brave"},
		{"both", "brave", "brave"},
		{"auto", "all", "all"},
		{"brave", "searxng", "searxng"},
		{"searxng", "nonsense", "searxng"},
	}
	for _, c := range cases {
		s := &searchServer{resp: sampleResults}
		srv := newSearchServer(t, s)
		tool := NewWebSearchTool(srv.URL, "k", c.configured, 3)
		if _, err := tool.Run(context.Background(), map[string]any{"query": "q", "engine": c.asked}); err != nil {
			t.Fatalf("%s/%s: %v", c.configured, c.asked, err)
		}
		if got := s.reqs[0]["engine"]; got != c.want {
			t.Fatalf("configured %s, asked %s: engine sent %v, want %s", c.configured, c.asked, got, c.want)
		}
	}
}

func TestWebSearchErrors(t *testing.T) {
	t.Run("gateway error", func(t *testing.T) {
		s := &searchServer{code: http.StatusUnauthorized,
			resp: `{"error":{"message":"invalid api key","code":"invalid_api_key","type":"auth"}}`}
		srv := newSearchServer(t, s)
		tool := NewWebSearchTool(srv.URL, "bad", "", 0)
		_, err := tool.Run(context.Background(), map[string]any{"query": "q"})
		want := "web search: HTTP 401: invalid api key (auth)"
		if err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %q", err, want)
		}
	})
	t.Run("engine failed", func(t *testing.T) {
		s := &searchServer{resp: `{"object":"search","engines":["searxng"],"results":[],"errors":["searxng: timeout after 10s"]}`}
		srv := newSearchServer(t, s)
		tool := NewWebSearchTool(srv.URL, "k", "", 0)
		_, err := tool.Run(context.Background(), map[string]any{"query": "q"})
		if err == nil || !strings.Contains(err.Error(), "searxng: timeout after 10s") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("nothing found is not an error", func(t *testing.T) {
		s := &searchServer{resp: `{"object":"search","engines":["searxng"],"results":[],"errors":[]}`}
		srv := newSearchServer(t, s)
		tool := NewWebSearchTool(srv.URL, "k", "", 0)
		out, err := tool.Run(context.Background(), map[string]any{"query": "q"})
		if err != nil || !strings.Contains(out, "Ничего не найдено") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})
	t.Run("query is required", func(t *testing.T) {
		tool := NewWebSearchTool("http://127.0.0.1:9", "k", "", 0)
		_, err := tool.Run(context.Background(), map[string]any{"query": "   "})
		if err == nil || !strings.Contains(err.Error(), "query is required") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestNewWebSearchFromConfig(t *testing.T) {
	if NewWebSearchFromConfig(nil) != nil {
		t.Fatal("nil config must give no tool")
	}
	cfg := config.Default()
	if NewWebSearchFromConfig(cfg) != nil {
		t.Fatal("no keytron key, no tool")
	}
	cfg.Providers["keytron"] = config.ProviderConfig{Type: "openai", APIKey: "kp-1", BaseURL: "https://example.invalid/api/ai/v1"}
	tool := NewWebSearchFromConfig(cfg)
	if tool == nil || tool.APIKey != "kp-1" || tool.BaseURL != "https://example.invalid/api/ai/v1" || tool.Engine != "searxng" || tool.Limit != 5 {
		t.Fatalf("tool = %+v", tool)
	}
	cfg.Tools.Web.Disabled = true
	if NewWebSearchFromConfig(cfg) != nil {
		t.Fatal("disabled tool must not register")
	}
	if forced := NewWebSearchFromKey(cfg); forced == nil {
		t.Fatal("an explicit /web request must work with the automatic tool off")
	}
	cfg.Tools.Web.Engine = "brave"
	cfg.Tools.Web.Limit = 99
	cfg.Tools.Web.Disabled = false
	tool = NewWebSearchFromConfig(cfg)
	if tool.Engine != "brave" || tool.Limit != 20 {
		t.Fatalf("engine/limit = %s/%d", tool.Engine, tool.Limit)
	}
	delete(cfg.Providers, "keytron")
	cfg.Providers["keytron"] = config.ProviderConfig{Type: "openai", APIKey: "kp-2"}
	if base := NewWebSearchFromConfig(cfg).BaseURL; base != config.KeytronGateway {
		t.Fatalf("base url without an explicit one = %q", base)
	}
}

func TestWebConfigRoundTripsThroughTheFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ALLAN_SECRETS", "file")
	if err := os.MkdirAll(filepath.Join(home, ".allan"), 0o700); err != nil {
		t.Fatal(err)
	}
	def := config.Default()
	if def.Tools.Web.Disabled || def.Tools.Web.Engine != config.DefaultWebEngine || def.Tools.Web.Limit != config.DefaultWebLimit {
		t.Fatalf("defaults = %+v", def.Tools.Web)
	}
	def.Tools.Web.Disabled = true
	def.Tools.Web.Engine = "both"
	def.Tools.Web.Limit = 8
	if err := config.Save(def); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Tools.Web.Disabled || loaded.Tools.Web.Engine != "both" || loaded.Tools.Web.Limit != 8 {
		t.Fatalf("loaded = %+v", loaded.Tools.Web)
	}
}

func TestWebSearchNote(t *testing.T) {
	note := WebSearchNote("[1] something")
	if !strings.HasPrefix(note, "[Веб-поиск по твоему запросу уже выполнен") || !strings.HasSuffix(note, "\n\n[1] something") {
		t.Fatalf("note = %q", note)
	}
}
