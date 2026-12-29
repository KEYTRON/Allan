package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/keytron/allan/agent/internal/backend"
)

// FastApplyTool merges partial code edits into an existing file via MorphLLM Fast Apply.
// Registered only when the user opts into [tools.morph] fast_apply = true and has a Morph key.
type FastApplyTool struct {
	Workspace string
	Client    *backend.MorphClient
}

func NewFastApplyTool(workspace string, client *backend.MorphClient) *FastApplyTool {
	return &FastApplyTool{Workspace: workspace, Client: client}
}

func (f *FastApplyTool) Name() string { return "fast_apply" }

func (f *FastApplyTool) Description() string {
	return "Apply a partial code edit snippet (using '// ... existing code ...' markers) to an existing file via MorphLLM Fast Apply."
}

func (f *FastApplyTool) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":        map[string]any{"type": "string", "description": "File path to edit"},
			"instruction": map[string]any{"type": "string", "description": "One-sentence description of the edit"},
			"update":      map[string]any{"type": "string", "description": "Code edit snippet with '// ... existing code ...' for unchanged parts"},
		},
		"required": []string{"path", "instruction", "update"},
	}
}

func (f *FastApplyTool) Run(ctx context.Context, params map[string]any) (string, error) {
	path, _ := params["path"].(string)
	instruction, _ := params["instruction"].(string)
	update, _ := params["update"].(string)
	if path == "" || update == "" {
		return "", fmt.Errorf("path and update are required")
	}
	full := path
	if !filepath.IsAbs(full) {
		full = filepath.Join(f.Workspace, full)
	}
	orig, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	merged, err := f.Client.FastApply(ctx, instruction, string(orig), update, "")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(full, []byte(merged), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("fast_apply updated %s (%d -> %d bytes)", path, len(orig), len(merged)), nil
}
