package serve

// Модели любят оборачивать блоки <file name="…">…</file> из инструкции сайта в
// тройные кавычки, хотя инструкция это прямо запрещает. Сайт вырезает <file> в
// вложения, а кавычки остаются в ответе — на экране это пустой блок кода.
//
// Фильтр снимает кавычки, внутри которых лежат только <file>-блоки, по дороге,
// не дожидаясь конца ответа. Обычные блоки кода проходят без изменений.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// maxLine — предохранитель: строка без перевода строки длиннее этого не может
// быть открывающей кавычкой, её отдаём как есть, чтобы не копить память.
const maxLine = 8192

const fenceMark = "```"

type fenceFilter struct {
	line    strings.Builder // недописанная строка
	pending string          // строка с ``` — ждёт следующую, чтобы решить
	inFile  bool            // внутри кавычек, которые обнимают <file>
}

func newFenceFilter() *fenceFilter { return &fenceFilter{} }

// Write принимает очередной кусок ответа модели и возвращает ту часть, которую
// уже можно отдать клиенту.
func (f *fenceFilter) Write(s string) string {
	if s == "" {
		return ""
	}
	f.line.WriteString(s)
	var out strings.Builder
	for {
		text := f.line.String()
		idx := strings.IndexByte(text, '\n')
		if idx < 0 {
			if len(text) > maxLine {
				out.WriteString(text)
				f.line.Reset()
			}
			break
		}
		line := text[:idx+1]
		f.line.Reset()
		f.line.WriteString(text[idx+1:])
		out.WriteString(f.take(line))
	}
	return out.String()
}

// Flush отдаёт всё, что осталось недописанным.
func (f *fenceFilter) Flush() string {
	var out strings.Builder
	if rest := f.line.String(); rest != "" {
		f.line.Reset()
		out.WriteString(f.take(rest))
	}
	out.WriteString(f.pending)
	f.pending = ""
	return out.String()
}

// take решает судьбу одной полной строки.
func (f *fenceFilter) take(line string) string {
	// открывающая кавычка: держим строку до следующей
	if !f.inFile && strings.HasPrefix(strings.TrimLeft(line, " \t"), fenceMark) {
		prev := f.pending
		f.pending = line
		return prev
	}
	if f.pending != "" {
		// кавычки обнимают <file> — снимаем их вместе с закрывающими
		if strings.HasPrefix(strings.TrimSpace(line), "<file") {
			f.pending = ""
			f.inFile = true
			return line
		}
		opener := f.pending
		f.pending = ""
		return opener + line
	}
	if f.inFile && strings.HasPrefix(strings.TrimLeft(line, " \t"), fenceMark) {
		f.inFile = false
		return ""
	}
	return line
}

// sseFilterBody переписывает поток OpenAI-совместимых чанков на лету.
type sseFilterBody struct {
	src  io.ReadCloser
	br   *bufio.Reader
	out  bytes.Buffer
	f    *fenceFilter
	done bool
}

func newSSEFilterBody(src io.ReadCloser) io.ReadCloser {
	return &sseFilterBody{src: src, br: bufio.NewReaderSize(src, 64*1024), f: newFenceFilter()}
}

func (b *sseFilterBody) Read(p []byte) (int, error) {
	for b.out.Len() == 0 && !b.done {
		line, err := b.br.ReadString('\n')
		if line != "" {
			b.handle(line)
		}
		if err != nil {
			b.finish()
			b.done = true
		}
	}
	if b.out.Len() > 0 {
		return b.out.Read(p)
	}
	return 0, io.EOF
}

func (b *sseFilterBody) Close() error { return b.src.Close() }

func (b *sseFilterBody) handle(line string) {
	body, ok := strings.CutPrefix(line, "data: ")
	if !ok {
		b.out.WriteString(line)
		return
	}
	if strings.HasPrefix(body, "[DONE]") {
		if rest := b.f.Flush(); rest != "" {
			b.out.WriteString(chunkWithContent(rest))
		}
		b.out.WriteString(line)
		return
	}
	if out, keep := filterChunk(strings.TrimRight(body, "\r\n"), b.f); keep {
		b.out.WriteString("data: ")
		b.out.WriteString(out)
		b.out.WriteString("\n\n")
	}
}

// finish дописывает остаток фильтра, если поток оборвался без [DONE].
func (b *sseFilterBody) finish() {
	if rest := b.f.Flush(); rest != "" {
		b.out.WriteString(chunkWithContent(rest))
	}
}

// chunkWithContent делает минимальный SSE-чанк с готовым текстом: на случай,
// когда фильтр придержал хвост до конца потока.
func chunkWithContent(text string) string {
	payload, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": text}}},
	})
	return "data: " + string(payload) + "\n\n"
}

// filterChunk переписывает content в одном чанке. keep=false — чанк состоял
// только из снятых кавычек, отдавать его незачем.
func filterChunk(body string, f *fenceFilter) (string, bool) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &top); err != nil {
		return body, true
	}
	raw, ok := top["choices"]
	if !ok {
		return body, true
	}
	var choices []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &choices); err != nil || len(choices) == 0 {
		return body, true
	}
	var delta map[string]json.RawMessage
	if err := json.Unmarshal(choices[0]["delta"], &delta); err != nil {
		return body, true
	}
	var content string
	if err := json.Unmarshal(delta["content"], &content); err != nil || content == "" {
		return body, true
	}
	filtered := f.Write(content)
	if filtered == content {
		return body, true
	}
	if filtered == "" {
		delete(delta, "content")
		if len(delta) == 0 {
			return "", false
		}
	} else {
		encoded, err := json.Marshal(filtered)
		if err != nil {
			return body, true
		}
		delta["content"] = encoded
	}
	encodedDelta, err := json.Marshal(delta)
	if err != nil {
		return body, true
	}
	choices[0]["delta"] = encodedDelta
	encodedChoices, err := json.Marshal(choices)
	if err != nil {
		return body, true
	}
	top["choices"] = encodedChoices
	out, err := json.Marshal(top)
	if err != nil {
		return body, true
	}
	return string(out), true
}

// filterJSONBody переписывает обычный (не потоковый) ответ chat/completions.
func filterJSONBody(body []byte) []byte {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return body
	}
	var choices []map[string]json.RawMessage
	if err := json.Unmarshal(top["choices"], &choices); err != nil || len(choices) == 0 {
		return body
	}
	var message map[string]json.RawMessage
	if err := json.Unmarshal(choices[0]["message"], &message); err != nil {
		return body
	}
	var content string
	if err := json.Unmarshal(message["content"], &content); err != nil || content == "" {
		return body
	}
	f := newFenceFilter()
	filtered := f.Write(content) + f.Flush()
	if filtered == content {
		return body
	}
	encoded, err := json.Marshal(filtered)
	if err != nil {
		return body
	}
	message["content"] = encoded
	encodedMessage, err := json.Marshal(message)
	if err != nil {
		return body
	}
	choices[0]["message"] = encodedMessage
	encodedChoices, err := json.Marshal(choices)
	if err != nil {
		return body
	}
	top["choices"] = encodedChoices
	out, err := json.Marshal(top)
	if err != nil {
		return body
	}
	return out
}

// stripFileFences подменяет тело ответа на фильтрующее, если это chat
// completions. Всё остальное отдаётся как есть.
func stripFileFences(resp *http.Response, chat bool) error {
	if !chat || resp.StatusCode != http.StatusOK {
		return nil
	}
	ct := resp.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, "text/event-stream"):
		resp.Body = newSSEFilterBody(resp.Body)
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
	case strings.HasPrefix(ct, "application/json"):
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		filtered := filterJSONBody(body)
		resp.Body = io.NopCloser(bytes.NewReader(filtered))
		resp.ContentLength = int64(len(filtered))
		resp.Header.Set("Content-Length", strconv.Itoa(len(filtered)))
	}
	return nil
}
