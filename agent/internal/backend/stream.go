package backend

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Delta is one piece of a reply, delivered while the model is still writing.
type Delta struct {
	Text      string
	Reasoning string
}

// Streamer is a Backend that hands out a reply piece by piece. StreamChat
// still returns the complete Response, so the caller ends up with exactly
// what Chat would have given it.
type Streamer interface {
	StreamChat(ctx context.Context, messages []Message, tools []ToolDef, onDelta func(Delta)) (*Response, error)
}

// errStreamEnd stops the SSE reader once the provider has said it is done.
var errStreamEnd = errors.New("end of stream")

// readSSE calls fn with the data of every server-sent event. Only "data:"
// lines matter: event names, comments and keep-alives are skipped, and one
// payload may span several data lines.
func readSSE(ctx context.Context, body io.Reader, fn func(data string) error) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var pending []string
	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		data := strings.Join(pending, "\n")
		pending = pending[:0]
		return fn(data)
	}
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := sc.Text()
		switch {
		case line == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(line, "data:"):
			pending = append(pending, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return sc.Err()
}

type oaiError struct {
	Message  string `json:"message"`
	Type     string `json:"type"`
	Code     any    `json:"code"`
	Metadata *struct {
		Raw        string `json:"raw"`
		Provider   string `json:"provider_name"`
		RemedyHint string `json:"remedy_hint"`
	} `json:"metadata"`
}

// APIError turns an HTTP error body into a message a person can read in a
// terminal: the useful text sits in error.message or error.metadata.raw, and
// the raw JSON of a gateway is a wall of noise.
func APIError(where string, status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	var env struct {
		Error oaiError `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && env.Error.Message != "" {
		msg = env.Error.Message
		if m := env.Error.Metadata; m != nil {
			if m.Raw != "" {
				msg = m.Raw
			}
			if m.RemedyHint != "" && !strings.Contains(strings.ToLower(msg), strings.ToLower(m.RemedyHint)) {
				msg = strings.TrimSpace(msg + " " + m.RemedyHint)
			}
		}
		if env.Error.Type != "" && !strings.Contains(strings.ToLower(msg), strings.ToLower(env.Error.Type)) {
			msg = strings.TrimSpace(msg + " (" + env.Error.Type + ")")
		}
	}
	return fmt.Errorf("%s: HTTP %d: %s", where, status, clipLine(msg, 600))
}

// clipLine flattens whitespace and shortens a message on a rune boundary.
func clipLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

// parseArguments decodes a tool call's arguments. A model that produced
// something which is not a JSON object gets the raw text back in the second
// return value, so the agent can tell it about the mistake instead of
// silently running the tool with no arguments.
func parseArguments(raw string) (map[string]any, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return map[string]any{}, ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil || args == nil {
		return nil, clipLine(raw, 2000)
	}
	return args, ""
}

// EstimateTokens is a rough token count for when a provider reports no usage
// in a stream (~4 runes per token).
func EstimateTokens(s string) int {
	if s == "" {
		return 0
	}
	return len([]rune(s))/4 + 1
}

func estimatePromptTokens(messages []Message, tools []ToolDef) int {
	n := 0
	for _, m := range messages {
		n += EstimateTokens(m.Content) + 8
		for _, tc := range m.ToolCalls {
			b, _ := json.Marshal(tc.Arguments)
			n += EstimateTokens(tc.Name+string(b)) + 16
		}
	}
	if len(tools) > 0 {
		b, _ := json.Marshal(toOAITools(tools))
		n += EstimateTokens(string(b))
	}
	return n
}

// streamOptionsRejected reports a 400 that blames stream_options: a few
// strict servers refuse the field instead of ignoring it.
func streamOptionsRejected(status int, body []byte) bool {
	return (status == 400 || status == 422 || status == 500) &&
		strings.Contains(strings.ToLower(string(body)), "stream_options")
}

// oaiStreamContent accepts delta.content as a plain string (nearly everyone)
// and as an array of typed parts (a few gateways).
type oaiStreamContent string

func (c *oaiStreamContent) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*c = oaiStreamContent(s)
		return nil
	}
	*c = ""
	if b[0] != '[' {
		return nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(b, &parts); err != nil {
		return nil
	}
	for _, p := range parts {
		if p.Type == "" || p.Type == "text" || p.Type == "output_text" {
			*c += oaiStreamContent(p.Text)
		}
	}
	return nil
}

type oaiUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type oaiChunk struct {
	Error *oaiError `json:"error"`
	Usage *oaiUsage `json:"usage"`
	// a few gateways wrap the list instead of sending a bare error object
	Type    string `json:"type"`
	Choices []struct {
		Delta struct {
			Content          oaiStreamContent `json:"content"`
			ReasoningContent string           `json:"reasoning_content"`
			Reasoning        string           `json:"reasoning"`
			ToolCalls        []oaiToolCall    `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

// oaiStreamCollector assembles a complete reply out of streamed fragments:
// tool calls arrive as pieces keyed by index or id, usage comes in the last
// chunk (if at all).
type oaiStreamCollector struct {
	text      strings.Builder
	reasoning strings.Builder
	calls     []ToolCall
	// one call is addressed by index, and the first fragment also carries
	// its id: servers drop either of the two on the later fragments
	byIndex map[int]int
	byID    map[string]int
	stop    string
	in, out int
}

func (c *oaiStreamCollector) toolCall(tc oaiToolCall) {
	i, ok := -1, false
	if tc.ID != "" {
		i, ok = c.byID[tc.ID]
	}
	if !ok {
		i, ok = c.byIndex[tc.Index]
	}
	if !ok {
		i = len(c.calls)
		c.calls = append(c.calls, ToolCall{})
	}
	if tc.ID != "" {
		c.byID[tc.ID] = i
		c.calls[i].ID = tc.ID
	}
	c.byIndex[tc.Index] = i
	// names arrive whole or in fragments; a server that repeats the whole
	// name on every chunk must not get it glued twice
	if n := tc.Function.Name; n != "" && !strings.HasSuffix(c.calls[i].Name, n) {
		c.calls[i].Name += n
	}
	c.calls[i].RawArgs += tc.Function.Arguments
}

func (c *oaiStreamCollector) response(messages []Message, tools []ToolDef) *Response {
	out := &Response{
		Content:   c.text.String(),
		Reasoning: strings.TrimSpace(c.reasoning.String()),
		Stop:      c.stop,
		TokensIn:  c.in,
		TokensOut: c.out,
	}
	for i := range c.calls {
		args, raw := parseArguments(c.calls[i].RawArgs)
		c.calls[i].Arguments, c.calls[i].RawArgs = args, raw
		if c.calls[i].ID == "" {
			c.calls[i].ID = fmt.Sprintf("call_%d", i)
		}
	}
	out.ToolCalls = c.calls
	if out.TokensIn == 0 {
		out.TokensIn = estimatePromptTokens(messages, tools)
	}
	if out.TokensOut == 0 {
		generated := out.Content + out.Reasoning
		for _, tc := range out.ToolCalls {
			generated += tc.Name + tc.RawArgs
			if tc.Arguments != nil {
				b, _ := json.Marshal(tc.Arguments)
				generated += string(b)
			}
		}
		out.TokensOut = EstimateTokens(generated)
	}
	return out
}

// StreamChat streams /chat/completions and returns the same Response Chat
// would. Compared to Chat it asks for usage in the last chunk, and it repeats
// the request once without stream_options or without the thinking level if
// the server rejects those fields.
func (o *OpenAILike) StreamChat(ctx context.Context, messages []Message, tools []ToolDef, onDelta func(Delta)) (*Response, error) {
	for attempt := 0; attempt < 3; attempt++ {
		body := oaiRequest{
			Model:    o.model,
			Messages: toOAIMessages(messages),
			Tools:    toOAITools(tools),
			Stream:   true,
		}
		o.applyEffort(&body)
		if !o.noStreamOpts {
			body.StreamOptions = map[string]any{"include_usage": true}
		}
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/chat/completions", bytes.NewReader(buf))
		if err != nil {
			return nil, err
		}
		o.authHeaders(req)
		req.Header.Set("Accept", "text/event-stream")
		resp, err := o.client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			switch {
			case (body.ReasoningEffort != "" || body.Reasoning != nil) && effortRejected(resp.StatusCode, data):
				o.noEffort = true
			case body.StreamOptions != nil && streamOptionsRejected(resp.StatusCode, data):
				o.noStreamOpts = true
			default:
				return nil, APIError(o.name, resp.StatusCode, data)
			}
			continue
		}
		out, err := o.readStream(ctx, resp.Body, messages, tools, onDelta)
		resp.Body.Close()
		return out, err
	}
	return nil, fmt.Errorf("%s: server keeps rejecting the request", o.name)
}

func (o *OpenAILike) readStream(ctx context.Context, body io.Reader, messages []Message, tools []ToolDef, onDelta func(Delta)) (*Response, error) {
	c := &oaiStreamCollector{byIndex: map[int]int{}, byID: map[string]int{}}
	var streamErr error
	emit := func(d Delta) {
		if onDelta != nil {
			onDelta(d)
		}
	}
	err := readSSE(ctx, body, func(data string) error {
		if data == "[DONE]" {
			return errStreamEnd
		}
		var chunk oaiChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil // a comment or a service line that is not JSON
		}
		if chunk.Error == nil && chunk.Type == "error" {
			chunk.Error = &oaiError{Message: data}
		}
		if chunk.Error != nil {
			streamErr = fmt.Errorf("%s: %s", o.name, clipLine(chunk.Error.Message, 600))
			return errStreamEnd
		}
		if chunk.Usage != nil {
			c.in, c.out = chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens
		}
		if len(chunk.Choices) == 0 {
			return nil
		}
		ch := chunk.Choices[0]
		if ch.FinishReason != "" {
			c.stop = ch.FinishReason
		}
		if txt := string(ch.Delta.Content); txt != "" {
			c.text.WriteString(txt)
			emit(Delta{Text: txt})
		}
		if r := ch.Delta.ReasoningContent + ch.Delta.Reasoning; r != "" {
			c.reasoning.WriteString(r)
			emit(Delta{Reasoning: r})
		}
		for _, tc := range ch.Delta.ToolCalls {
			c.toolCall(tc)
		}
		return nil
	})
	if errors.Is(err, errStreamEnd) {
		err = streamErr
	}
	return c.response(messages, tools), err
}

// ---- Anthropic ----

type anthStreamEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	ContentBlock anthBlock    `json:"content_block"`
	Message      anthResponse `json:"message"`
	Usage        struct {
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type anthStreamBlock struct {
	kind string
	id   string
	name string
	text strings.Builder
	json strings.Builder
}

// StreamChat streams /v1/messages and returns the same Response Chat would.
// Thinking blocks are reported as reasoning deltas.
func (a *Anthropic) StreamChat(ctx context.Context, messages []Message, tools []ToolDef, onDelta func(Delta)) (*Response, error) {
	system, msgs := toAnthropicMessages(messages)
	for attempt := 0; attempt < 3; attempt++ {
		body := anthRequest{
			Model:        a.model,
			System:       system,
			Messages:     msgs,
			Tools:        toAnthropicTools(tools),
			MaxTokens:    16000,
			Stream:       true,
			OutputConfig: a.outputConfig(),
		}
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", a.baseURL+"/v1/messages", bytes.NewReader(buf))
		if err != nil {
			return nil, err
		}
		a.headers(req)
		req.Header.Set("Accept", "text/event-stream")
		resp, err := a.client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if body.OutputConfig != nil && effortRejected(resp.StatusCode, data) {
				a.noEffort = true
				continue
			}
			return nil, APIError("anthropic", resp.StatusCode, data)
		}
		out, err := a.readStream(ctx, resp.Body, messages, tools, onDelta)
		resp.Body.Close()
		return out, err
	}
	return nil, fmt.Errorf("anthropic: server keeps rejecting the request")
}

func (a *Anthropic) readStream(ctx context.Context, body io.Reader, messages []Message, tools []ToolDef, onDelta func(Delta)) (*Response, error) {
	emit := func(d Delta) {
		if onDelta != nil {
			onDelta(d)
		}
	}
	blocks := map[int]*anthStreamBlock{}
	var order []int
	block := func(i int, kind string) *anthStreamBlock {
		b := blocks[i]
		if b == nil {
			b = &anthStreamBlock{kind: kind}
			blocks[i] = b
			order = append(order, i)
		}
		return b
	}
	out := &Response{}
	var streamErr error
	err := readSSE(ctx, body, func(data string) error {
		var ev anthStreamEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil
		}
		switch ev.Type {
		case "error":
			if ev.Error != nil {
				streamErr = fmt.Errorf("anthropic: %s: %s", ev.Error.Type, clipLine(ev.Error.Message, 600))
			} else {
				streamErr = fmt.Errorf("anthropic: %s", clipLine(data, 600))
			}
			return errStreamEnd
		case "message_start":
			out.TokensIn = ev.Message.Usage.InputTokens
			out.TokensOut = ev.Message.Usage.OutputTokens
		case "content_block_start":
			b := block(ev.Index, ev.ContentBlock.Type)
			b.id, b.name = ev.ContentBlock.ID, ev.ContentBlock.Name
		case "content_block_delta":
			switch ev.Delta.Type {
			case "text_delta":
				b := block(ev.Index, "text")
				b.text.WriteString(ev.Delta.Text)
				emit(Delta{Text: ev.Delta.Text})
			case "thinking_delta":
				b := block(ev.Index, "thinking")
				b.text.WriteString(ev.Delta.Thinking)
				emit(Delta{Reasoning: ev.Delta.Thinking})
			case "input_json_delta":
				b := block(ev.Index, "tool_use")
				b.json.WriteString(ev.Delta.PartialJSON)
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				out.Stop = ev.Delta.StopReason
			}
			if ev.Usage.OutputTokens > 0 {
				out.TokensOut = ev.Usage.OutputTokens
			}
		case "message_stop":
			return errStreamEnd
		}
		return nil
	})
	if errors.Is(err, errStreamEnd) {
		err = streamErr
	}
	var reasoning strings.Builder
	for _, i := range order {
		b := blocks[i]
		switch b.kind {
		case "text":
			out.Content += b.text.String()
		case "thinking":
			reasoning.WriteString(b.text.String())
		case "tool_use":
			args, raw := parseArguments(b.json.String())
			call := ToolCall{ID: b.id, Name: b.name, Arguments: args, RawArgs: raw}
			if call.ID == "" {
				call.ID = fmt.Sprintf("call_%d", i)
			}
			out.ToolCalls = append(out.ToolCalls, call)
		}
	}
	out.Reasoning = strings.TrimSpace(reasoning.String())
	if out.TokensIn == 0 {
		out.TokensIn = estimatePromptTokens(messages, tools)
	}
	if out.TokensOut == 0 {
		generated := out.Content + out.Reasoning
		for _, tc := range out.ToolCalls {
			generated += tc.Name + tc.RawArgs
			if tc.Arguments != nil {
				b, _ := json.Marshal(tc.Arguments)
				generated += string(b)
			}
		}
		out.TokensOut = EstimateTokens(generated)
	}
	return out, err
}
