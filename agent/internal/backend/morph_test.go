package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMorphPresetAndNotChat(t *testing.T) {
	for _, alias := range []string{"morph", "morphllm", "morph-ai"} {
		if got := NormalizeProvider(alias); got != "morph" {
			t.Errorf("NormalizeProvider(%q) = %q, want morph", alias, got)
		}
	}
	if DefaultBaseURL("morph") != MorphDefaultBaseURL {
		t.Errorf("DefaultBaseURL(morph) = %q", DefaultBaseURL("morph"))
	}
	for id, wantFiltered := range map[string]bool{
		"morph-glm53-744b":       false,
		"morph-kimik31":          false,
		"morph-v3-fast":          true,
		"morph-v3-large":         true,
		"morph-compactor":        true,
		"morph-warp-grep-v2.1":   true,
		"morph/morph-v3-fast":    true,
		"morph/morph-dsv41flash": false,
	} {
		if got := notChatName(id); got != wantFiltered {
			t.Errorf("notChatName(%q) = %v, want %v", id, got, wantFiltered)
		}
	}
}

func TestMorphFastApplyAndCompact(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/chat/completions":
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Model != MorphDefaultApplyModel {
				t.Errorf("unexpected apply model: %s", req.Model)
			}
			if len(req.Messages) != 1 || !strings.Contains(req.Messages[0].Content, "<instruction>") || !strings.Contains(req.Messages[0].Content, "<update>") {
				t.Errorf("malformed fast_apply prompt: %+v", req.Messages)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"content": "merged code"}},
				},
			})
		case "/compact":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["input"] == "" {
				http.Error(w, "missing input", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"output": "compacted summary"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mc := &MorphClient{BaseURL: srv.URL, APIKey: "test-key", HTTP: srv.Client()}
	merged, err := mc.FastApply(context.Background(), "add check", "orig", "update", "")
	if err != nil {
		t.Fatalf("FastApply: %v", err)
	}
	if merged != "merged code" {
		t.Fatalf("FastApply = %q, want merged code", merged)
	}
	compacted, err := mc.Compact(context.Background(), "long text", "focus", 0.4)
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if compacted != "compacted summary" {
		t.Fatalf("Compact = %q, want compacted summary", compacted)
	}
}
