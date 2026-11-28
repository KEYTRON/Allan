package serve

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// Модель оборачивает <file>-блок в кавычки: фильтр снимает их вместе с
// закрывающими, а тело файла отдаёт как есть.
func TestFenceFilterDropsFileFence(t *testing.T) {
	in := "Вот файл.\n```text\n<file name=\"main.asm\">\nuse16\n</file>\n```\nГотово."
	want := "Вот файл.\n<file name=\"main.asm\">\nuse16\n</file>\nГотово."
	f := newFenceFilter()
	if got := f.Write(in) + f.Flush(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// Обычный блок кода остаётся нетронутым.
func TestFenceFilterKeepsCode(t *testing.T) {
	in := "Пример:\n```python\nprint(1)\n```\nВсё."
	f := newFenceFilter()
	if got := f.Write(in) + f.Flush(); got != in {
		t.Fatalf("code fence changed: %q", got)
	}
}

// Поток приходит кусками по одному байту: результат тот же.
func TestFenceFilterChunked(t *testing.T) {
	in := "Вот файл.\n```text\n<file name=\"a.txt\">\nпривет\n</file>\n```\nГотово."
	want := "Вот файл.\n<file name=\"a.txt\">\nпривет\n</file>\nГотово."
	f := newFenceFilter()
	var out strings.Builder
	for i := 0; i < len(in); i++ {
		out.WriteString(f.Write(in[i : i+1]))
	}
	out.WriteString(f.Flush())
	if out.String() != want {
		t.Fatalf("got %q\nwant %q", out.String(), want)
	}
}

// Незакрытая кавычка в конце ответа не теряется.
func TestFenceFilterFlushesOpenFence(t *testing.T) {
	in := "```\n<file name=\"a.txt\">\nбез конца"
	f := newFenceFilter()
	got := f.Write(in) + f.Flush()
	if !strings.Contains(got, "без конца") {
		t.Fatalf("tail lost: %q", got)
	}
}

// Несколько файловых блоков подряд: каждая пара кавычек снимается.
func TestFenceFilterSeveralFiles(t *testing.T) {
	in := "```\n<file name=\"a\">1</file>\n```\n```\n<file name=\"b\">2</file>\n```\nконец"
	want := "<file name=\"a\">1</file>\n<file name=\"b\">2</file>\nконец"
	f := newFenceFilter()
	if got := f.Write(in) + f.Flush(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// SSE: чанк с открывающей кавычкой пропадает, текст файла доходит.
func TestSSEFilterBody(t *testing.T) {
	chunks := []string{
		`{"choices":[{"delta":{"role":"assistant"}}]}`,
		"{\"choices\":[{\"delta\":{\"content\":\"```text\\n\"}}]}",
		`{"choices":[{"delta":{"content":"<file name=\"a.txt\">\nпривет\n</file>\n"}}]}`,
		"{\"choices\":[{\"delta\":{\"content\":\"```\\n\"}}]}",
		`{"choices":[{"delta":{"content":"Готово."}}]}`,
	}
	var sse strings.Builder
	for _, c := range chunks {
		sse.WriteString("data: " + c + "\n\n")
	}
	sse.WriteString("data: [DONE]\n\n")

	body := newSSEFilterBody(io.NopCloser(strings.NewReader(sse.String())))
	var got strings.Builder
	buf := make([]byte, 64)
	for {
		n, err := body.Read(buf)
		got.Write(buf[:n])
		if err != nil {
			break
		}
	}
	text := got.String()
	if strings.Contains(text, "```") {
		t.Fatalf("fence survived: %s", text)
	}
	if !strings.Contains(text, "привет") || !strings.Contains(text, "Готово.") {
		t.Fatalf("content lost: %s", text)
	}
	if !strings.Contains(text, "[DONE]") {
		t.Fatalf("no [DONE]: %s", text)
	}
}

// Непотоковый ответ: content очищается, остальные поля не переписываются.
func TestFilterJSONBody(t *testing.T) {
	in := `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"` +
		"```\\n<file name=\\\"a\\\">1</file>\\n```" + `"}}],"usage":{"prompt_tokens":5}}`
	out := filterJSONBody([]byte(in))
	var got struct {
		ID      string
		Choices []struct {
			Message struct{ Content string }
		}
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		}
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Choices[0].Message.Content, "```") {
		t.Fatalf("fence survived: %q", got.Choices[0].Message.Content)
	}
	if got.ID != "x" || got.Usage.PromptTokens != 5 {
		t.Fatalf("other fields changed: %s", out)
	}
}
