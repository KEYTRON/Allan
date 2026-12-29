package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type sseServer struct{ bodies [][]byte }

func newSSE(t *testing.T, chunks ...string) (*sseServer, *httptest.Server) {
	t.Helper()
	s := &sseServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.bodies = append(s.bodies, raw)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprint(w, c)
		}
	}))
	t.Cleanup(srv.Close)
	return s, srv
}

func dataLines(payloads ...string) string {
	var b strings.Builder
	for _, p := range payloads {
		if p == "" {
			b.WriteString("\r\n") // blank line ends an event, CRLF like some proxies send
			continue
		}
		b.WriteString("data: " + p + "\r\n\r\n")
	}
	return b.String()
}

func TestStreamChatCollectsTextReasoningToolsAndUsage(t *testing.T) {
	body := dataLines(
		`{"choices":[{"index":0,"delta":{"role":"assistant","reasoning":"We need to call"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":null,"reasoning":" the tool"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":"Let me check","role":"assistant"},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":null,"tool_calls":[{"index":0,"id":"call-1","type":"function","function":{"name":"get_weather","arguments":""}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":null,"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{"content":null,"tool_calls":[{"index":0,"function":{"arguments":" \"Amsterdam\"}"}}]},"finish_reason":null}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"choices":[],"usage":{"prompt_tokens":281,"completion_tokens":41}}`,
		`[DONE]`,
	)
	_, srv := newSSE(t, body)
	be := NewOpenAILike("stub", srv.URL, "k", "m")
	var texts []string
	var reasoning []string
	resp, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "weather?"}}, []ToolDef{{Name: "get_weather"}}, func(d Delta) {
		if d.Text != "" {
			texts = append(texts, d.Text)
		}
		if d.Reasoning != "" {
			reasoning = append(reasoning, d.Reasoning)
		}
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if resp.Content != "Let me check" {
		t.Fatalf("content = %q", resp.Content)
	}
	if resp.Reasoning != "We need to call the tool" {
		t.Fatalf("reasoning = %q", resp.Reasoning)
	}
	if strings.Join(texts, "") != "Let me check" || strings.Join(reasoning, "") != "We need to call the tool" {
		t.Fatalf("deltas text=%v reasoning=%v", texts, reasoning)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	tc := resp.ToolCalls[0]
	if tc.ID != "call-1" || tc.Name != "get_weather" || tc.Arguments["city"] != "Amsterdam" || tc.RawArgs != "" {
		t.Fatalf("tool call = %+v", tc)
	}
	if resp.TokensIn != 281 || resp.TokensOut != 41 || resp.Stop != "tool_calls" {
		t.Fatalf("usage/stop = %+v", resp)
	}
}

func TestStreamChatToleratesOddFramingAndRepeatingNames(t *testing.T) {
	// no space after "data:", comment lines, content as typed parts, a server
	// that repeats id+name on every chunk, no usage at all
	body := ": OPENROUTER PROCESSING\n\n" +
		`data:{"choices":[{"index":0,"delta":{"content":[{"type":"text","text":"Hi "}]}}]}` + "\n\n" +
		`data:{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a1","function":{"name":"search","arguments":"{\"q\":"}}]}}]}` + "\n\n" +
		`data:{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"a1","function":{"name":"search","arguments":"\"go\"}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n"
	_, srv := newSSE(t, body)
	be := NewOpenAILike("stub", srv.URL, "", "m")
	resp, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, nil)
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if resp.Content != "Hi " {
		t.Fatalf("content = %q", resp.Content)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "search" || resp.ToolCalls[0].Arguments["q"] != "go" {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	if resp.TokensIn <= 0 || resp.TokensOut <= 0 {
		t.Fatalf("usage should be estimated when absent: %+v", resp)
	}
}

func TestStreamChatKeepsUnparseableArgumentsAsRaw(t *testing.T) {
	body := dataLines(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"bash","arguments":"{\"command\": \"ls -la"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`[DONE]`,
	)
	_, srv := newSSE(t, body)
	be := NewOpenAILike("stub", srv.URL, "", "m")
	resp, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, nil)
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	tc := resp.ToolCalls[0]
	if tc.Arguments != nil || tc.RawArgs != `{"command": "ls -la` {
		t.Fatalf("raw args not preserved: %+v", tc)
	}
	// such a call must still serialise into a valid request when it sits in the history
	msgs := toOAIMessages([]Message{{Role: RoleAssistant, ToolCalls: resp.ToolCalls}})
	if !strings.Contains(msgs[0].ToolCalls[0].Function.Arguments, "{}") {
		t.Fatalf("nil arguments serialised as %q", msgs[0].ToolCalls[0].Function.Arguments)
	}
}

func TestStreamChatRetriesWithoutStreamOptions(t *testing.T) {
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, raw)
		if strings.Contains(string(raw), "stream_options") {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"unknown field stream_options","type":"invalid_request_error"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, dataLines(`{"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}]}`, `[DONE]`))
	}))
	defer srv.Close()
	be := NewOpenAILike("stub", srv.URL, "", "m")
	resp, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, nil)
	if err != nil || resp.Content != "ok" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
	if len(bodies) != 2 {
		t.Fatalf("requests = %d, want 2", len(bodies))
	}
	if strings.Contains(string(bodies[1]), "stream_options") || !strings.Contains(string(bodies[0]), "include_usage") {
		t.Fatalf("retry did not drop stream_options: %s", bodies[1])
	}
}

func TestStreamChatErrorInsideStreamAndGatewayErrors(t *testing.T) {
	t.Run("error event", func(t *testing.T) {
		_, srv := newSSE(t, dataLines(`{"error":{"message":"upstream dropped the connection","code":502}}`))
		be := NewOpenAILike("stub", srv.URL, "", "m")
		_, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "upstream dropped the connection") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("rate limit reads like a sentence", func(t *testing.T) {
		gateway := `{"error":{"message":"Provider returned error","code":429,"metadata":{"raw":"glm is temporarily rate-limited upstream.","provider_name":"Decart","remedy_hint":"Retry shortly."}}}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, gateway)
		}))
		defer srv.Close()
		be := NewOpenAILike("keytron", srv.URL, "", "m")
		_, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, nil)
		if err == nil {
			t.Fatal("expected an error")
		}
		want := "keytron: HTTP 429: glm is temporarily rate-limited upstream. Retry shortly."
		if err.Error() != want {
			t.Fatalf("err = %q, want %q", err, want)
		}
		_, err = be.Chat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil)
		if err == nil || err.Error() != want {
			t.Fatalf("Chat err = %v", err)
		}
	})
}

func TestStreamChatStopsWhenContextIsCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"partial answer"}}]}`+"\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done() // the model keeps "writing" until the client hangs up
	}))
	defer srv.Close()
	be := NewOpenAILike("stub", srv.URL, "", "m")
	ctx, cancel := context.WithCancel(context.Background())
	deltas := make(chan string, 64)
	done := make(chan error, 1)
	var resp *Response
	go func() {
		var err error
		resp, err = be.StreamChat(ctx, []Message{{Role: RoleUser, Content: "x"}}, nil, func(d Delta) { deltas <- d.Text })
		done <- err
	}()
	select {
	case <-deltas:
	case <-time.After(5 * time.Second):
		t.Fatal("no delta arrived")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if resp == nil || resp.Content != "partial answer" {
			t.Fatalf("partial reply must come back with the error: %+v", resp)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("StreamChat did not return after cancel")
	}
}

func TestAnthropicStreamChat(t *testing.T) {
	events := []string{
		`{"type":"message_start","message":{"usage":{"input_tokens":25,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":" \"Oslo\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":18}}`,
		`{"type":"message_stop"}`,
	}
	var raw strings.Builder
	for _, e := range events {
		raw.WriteString("event: x\ndata: " + e + "\n\n")
	}
	rec, srv := newSSE(t, raw.String())
	be := NewAnthropic("k", "claude-x", srv.URL)
	var texts []string
	resp, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "weather in Oslo?"}}, nil, func(d Delta) {
		texts = append(texts, d.Text)
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if resp.Content != "Hello" || strings.Join(texts, "") != "Hello" {
		t.Fatalf("content=%q deltas=%v", resp.Content, texts)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "toolu_1" || resp.ToolCalls[0].Arguments["city"] != "Oslo" {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	if resp.TokensIn != 25 || resp.TokensOut != 18 || resp.Stop != "tool_use" {
		t.Fatalf("usage/stop = %+v", resp)
	}
	if len(rec.bodies) != 1 || !strings.Contains(string(rec.bodies[0]), `"stream":true`) {
		t.Fatalf("request must ask for exactly one stream: %s", rec.bodies)
	}
}

func TestAnthropicStreamChatThinkingAndErrors(t *testing.T) {
	t.Run("thinking is reasoning", func(t *testing.T) {
		body := "event: a\ndata: " + `{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}` + "\n\n" +
			"event: b\ndata: " + `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}` + "\n\n" +
			"event: c\ndata: " + `{"type":"message_stop"}` + "\n\n"
		_, srv := newSSE(t, body)
		be := NewAnthropic("k", "claude-x", srv.URL)
		var reasoning []string
		resp, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, func(d Delta) { reasoning = append(reasoning, d.Reasoning) })
		if err != nil {
			t.Fatalf("StreamChat: %v", err)
		}
		if resp.Reasoning != "hmm" || len(reasoning) != 1 {
			t.Fatalf("reasoning=%q deltas=%v", resp.Reasoning, reasoning)
		}
		if resp.TokensIn == 0 || resp.TokensOut == 0 {
			t.Fatalf("usage must be estimated: %+v", resp)
		}
	})
	t.Run("overloaded", func(t *testing.T) {
		body := "data: " + `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n"
		_, srv := newSSE(t, body)
		be := NewAnthropic("k", "claude-x", srv.URL)
		_, err := be.StreamChat(context.Background(), []Message{{Role: RoleUser, Content: "x"}}, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "overloaded_error: Overloaded") {
			t.Fatalf("err = %v", err)
		}
	})
}
