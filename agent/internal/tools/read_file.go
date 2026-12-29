package tools

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type ReadFileTool struct {
	Workspace string
	OnRead    func(path, content string)
}

func NewReadFileTool(workspace string) *ReadFileTool {
	return &ReadFileTool{Workspace: workspace}
}

func (r *ReadFileTool) Name() string { return "read_file" }

func (r *ReadFileTool) Description() string {
	return "Read a file from the filesystem. Returns the content with line numbers. For large files, supports start_line/end_line ranges."
}

func (r *ReadFileTool) Schema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":       map[string]any{"type": "string", "description": "File path (absolute or relative to workspace)"},
			"start_line": map[string]any{"type": "integer", "description": "First line to read (1-indexed)"},
			"end_line":   map[string]any{"type": "integer", "description": "Last line to read (inclusive)"},
		},
		"required": []string{"path"},
	}
}

func (r *ReadFileTool) resolve(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(r.Workspace, p)
}

const (
	maxFileSize     = 50 * 1024
	maxStreamedSize = 10 * 1024 * 1024
)

func paramInt(params map[string]any, key string) (int, bool) {
	switch v := params[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	}
	return 0, false
}

func (r *ReadFileTool) Run(ctx context.Context, params map[string]any) (string, error) {
	path, _ := params["path"].(string)
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	full := r.resolve(path)
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", path)
	}
	startLine, hasStart := paramInt(params, "start_line")
	endLine, hasEnd := paramInt(params, "end_line")
	if !hasStart || startLine < 1 {
		startLine = 1
	}
	if hasEnd && endLine < startLine {
		return "", fmt.Errorf("start_line > end_line")
	}

	// Stream line-by-line so huge files are never read whole into memory.
	f, err := os.Open(full)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var (
		sb        strings.Builder
		rawBuf    strings.Builder
		reader    = bufio.NewReaderSize(f, 32*1024)
		lineNo    = 0
		shown     = 0
		bytesRead int64
		truncated bool
	)
	hasRange := hasStart || hasEnd
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		line, err := reader.ReadString('\n')
		if len(line) == 0 && err == io.EOF {
			break
		}
		lineNo++
		trimmed := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if lineNo >= startLine && (!hasEnd || lineNo <= endLine) {
			if !hasRange && bytesRead+int64(len(trimmed))+1 > maxFileSize && shown > 0 {
				truncated = true
				break
			}
			if hasRange && bytesRead+int64(len(trimmed))+1 > maxStreamedSize && shown > 0 {
				truncated = true
				break
			}
			fmt.Fprintf(&sb, "%5d  %s\n", lineNo, trimmed)
			if r.OnRead != nil && rawBuf.Len() < maxFileSize {
				rawBuf.WriteString(trimmed)
				rawBuf.WriteByte('\n')
			}
			bytesRead += int64(len(trimmed)) + 1
			shown++
		}
		if hasEnd && lineNo >= endLine {
			break
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if shown == 0 && lineNo > 0 && startLine > lineNo {
		return "", fmt.Errorf("start_line (%d) exceeds file length (%d lines)", startLine, lineNo)
	}

	out := sb.String()
	if truncated {
		header := fmt.Sprintf("[warn] file %s is %d bytes; showing lines %d..%d (use start_line/end_line to read more)\n",
			path, info.Size(), startLine, startLine+shown-1)
		out = header + out
	}
	if r.OnRead != nil {
		r.OnRead(full, rawBuf.String())
	}
	return out, nil
}
