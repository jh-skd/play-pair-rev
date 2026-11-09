package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	sdk "github.com/cohesion-org/deepseek-go"
)

type searchFunc func(context.Context, string) ([]plan.Source, error)

func (f searchFunc) Search(ctx context.Context, q string) ([]plan.Source, error) { return f(ctx, q) }
func modelServer(t *testing.T, handler http.HandlerFunc, search Searcher) *DeepSeek {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	p, err := NewDeepSeek("test-key", server.Client(), search, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	p.client.BaseURL = server.URL + "/"
	return p
}
func completion(w http.ResponseWriter, message sdk.Message, finish string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(sdk.ChatCompletionResponse{ID: "response", Choices: []sdk.Choice{{Message: message, FinishReason: finish}}})
}
func TestModelSearchProvenance(t *testing.T) {
	calls, searches := 0, 0
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("SDK protocol")
		}
		var req sdk.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Model != sdk.DeepSeekV4Flash || req.ResponseFormat.Type != "json_object" || req.Thinking.Type != "disabled" {
			t.Error("model configuration")
		}
		if calls == 1 {
			completion(w, sdk.Message{Role: "assistant", ToolCalls: []sdk.ToolCall{{ID: "search-1", Type: "function", Function: sdk.ToolCallFunction{Name: "search_web", Arguments: `{"query":"杭州开放时间"}`}}}}, "tool_calls")
			return
		}
		if req.Messages[len(req.Messages)-1].Role != "tool" || req.Messages[len(req.Messages)-1].ToolCallID != "search-1" {
			t.Error("missing tool response")
		}
		completion(w, sdk.Message{Role: "assistant", Content: `{"reply":"已找到依据，票务仍需核实","draft":{"todos":[],"sources":[{"url":"https://fabricated.example"}],"facts":[{"claim":"开放时间","source_urls":["https://official.example/hours"],"pending":false,"note":""},{"claim":"余票","source_urls":["https://fabricated.example"],"pending":false,"note":""}]}}`}, "stop")
	}, searchFunc(func(_ context.Context, q string) ([]plan.Source, error) {
		searches++
		if q != "杭州开放时间" {
			t.Fatal(q)
		}
		return []plan.Source{{URL: "https://official.example/hours", Title: "营业信息", Excerpt: "9–17时", RetrievedAt: time.Now().UTC()}}, nil
	}))
	output, err := p.Generate(t.Context(), planning.Input{Idea: "去杭州"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || searches != 1 || len(output.Draft.Sources) != 1 || output.Draft.Sources[0].URL != "https://official.example/hours" || output.Draft.Facts[0].Pending || !output.Draft.Facts[1].Pending || len(output.Draft.Facts[1].SourceURLs) != 0 {
		t.Fatalf("%+v", output)
	}
}

func TestDeepSeekDiscussionUsesStructuredPublicOutput(t *testing.T) {
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		var req sdk.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.ResponseFormat.Type != "json_object" || len(req.Messages) != 2 {
			t.Error("unexpected negotiation request")
		}
		completion(w, sdk.Message{Content: `{"reply":"目前两人支持西湖","candidates":[{"name":"西湖","source_message_ids":["m1"]}]}`}, "stop")
	}, nil)

	output, err := p.Discuss(t.Context(), negotiation.AIRequest{
		Task: negotiation.AISummary, Prompt: "总结当前共识",
		Messages: []negotiation.DiscussionMessage{{ID: "m1", Content: "我支持西湖"}},
	})
	if err != nil || output.Reply != "目前两人支持西湖" ||
		len(output.Candidates) != 1 || output.Candidates[0].SourceMessageIDs[0] != "m1" {
		t.Fatalf("output = %+v, %v", output, err)
	}
}
func TestModelFailureBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		want    error
	}{
		{"rate limit", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":"secret"}`))
		}, fault.RateLimited},
		{"invalid JSON", func(w http.ResponseWriter, _ *http.Request) { completion(w, sdk.Message{Content: "not json"}, "stop") }, fault.Unavailable},
		{"truncated output", func(w http.ResponseWriter, _ *http.Request) {
			completion(w, sdk.Message{Content: `{"reply":"incomplete"}`}, "length")
		}, fault.Unavailable},
		{"tool budget", func(w http.ResponseWriter, _ *http.Request) {
			calls := []sdk.ToolCall{}
			for i := 0; i < 4; i++ {
				calls = append(calls, sdk.ToolCall{ID: "x", Type: "function", Function: sdk.ToolCallFunction{Name: "search_web", Arguments: `{"query":"x"}`}})
			}
			completion(w, sdk.Message{ToolCalls: calls}, "tool_calls")
		}, fault.Unavailable},
		{"oversized response", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("x", (2<<20)+1))) }, fault.Unavailable},
		{"bad gateway body", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"secret"}`))
		}, fault.Unavailable},
		{"unknown tool", func(w http.ResponseWriter, _ *http.Request) {
			completion(w, sdk.Message{ToolCalls: []sdk.ToolCall{{ID: "x", Type: "function", Function: sdk.ToolCallFunction{Name: "exec", Arguments: `{}`}}}}, "tool_calls")
		}, fault.Unavailable},
		{"oversized query", func(w http.ResponseWriter, _ *http.Request) {
			query := strings.Repeat("杭", maxSearchQueryRunes+1)
			completion(w, sdk.Message{ToolCalls: []sdk.ToolCall{{ID: "x", Type: "function", Function: sdk.ToolCallFunction{Name: "search_web", Arguments: `{"query":"` + query + `"}`}}}}, "tool_calls")
		}, fault.Unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := modelServer(t, tc.handler, searchFunc(func(context.Context, string) ([]plan.Source, error) { t.Fatal("unexpected search"); return nil, nil }))
			_, err := p.Generate(t.Context(), planning.Input{Idea: "x"})
			if !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("leaked response")
			}
		})
	}
}
func TestSearchFailureIsVisibleToModel(t *testing.T) {
	calls := 0
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			completion(w, sdk.Message{ToolCalls: []sdk.ToolCall{{ID: "x", Type: "function", Function: sdk.ToolCallFunction{Name: "search_web", Arguments: `{"query":"hours"}`}}}}, "tool_calls")
			return
		}
		var req sdk.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !strings.Contains(req.Messages[len(req.Messages)-1].Content, "search unavailable") {
			t.Error("hidden search failure")
		}
		completion(w, sdk.Message{Content: `{"reply":"收到","draft":{"title":"x","todos":[]}}`}, "stop")
	}, searchFunc(func(context.Context, string) ([]plan.Source, error) { return nil, fault.Unavailable }))
	out, err := p.Generate(t.Context(), planning.Input{Idea: "x"})
	if err != nil || out.Draft == nil || !strings.Contains(out.Reply, "搜索失败") || !out.Draft.HasBlockingTodos(nil) {
		t.Fatalf("%+v %v", out, err)
	}
}

func containsProblem(problems []string, want string) bool {
	for _, problem := range problems {
		if problem == want {
			return true
		}
	}
	return false
}
func TestDeepSeekSearchProtocol(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer search-key" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("search protocol")
		}
		var req struct {
			Query       string `json:"query"`
			Count       int    `json:"count"`
			NeedContent bool   `json:"need_content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Query != "query" || req.Count != 5 || !req.NeedContent {
			t.Error(req)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]string{
			{"url": "https://official.example/info", "title": strings.Repeat("t", 600), "summary": "fallback", "content": strings.Repeat("x", 4000)},
			{"url": "https://official.example/summary", "title": "summary", "summary": strings.Repeat("s", 4000), "content": " "},
			{"url": "file:///secret", "content": "bad"},
		}})
	}))
	defer server.Close()
	s := NewDeepSeekSearch("search-key", server.Client())
	s.endpoint = server.URL
	sources, err := s.Search(t.Context(), "query")
	if err != nil || len(sources) != 2 || len(sources[0].Title) != 500 || len(sources[0].Excerpt) != 3000 || len(sources[1].Excerpt) != 3000 || sources[0].RetrievedAt.IsZero() || !sources[1].RetrievedAt.Equal(sources[0].RetrievedAt) {
		t.Fatalf("%v %v", sources, err)
	}
}
func TestDeepSeekSearchRejectsInvalidQuery(t *testing.T) {
	s := NewDeepSeekSearch("key", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid query reached transport")
		return nil, nil
	})})
	for _, query := range []string{" ", strings.Repeat("杭", maxSearchQueryRunes+1)} {
		if _, err := s.Search(t.Context(), query); !errors.Is(err, fault.Invalid) {
			t.Fatalf("Search(%d runes) error = %v", len([]rune(query)), err)
		}
	}
}
func TestDeepSeekSearchAcceptsMaxQueryLength(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer server.Close()
	s := NewDeepSeekSearch("key", server.Client())
	s.endpoint = server.URL
	sources, err := s.Search(t.Context(), strings.Repeat("杭", maxSearchQueryRunes))
	if err != nil || len(sources) != 0 {
		t.Fatalf("sources = %v, error = %v", sources, err)
	}
}
func TestDeepSeekSearchFailureBoundaries(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"rate limit", http.StatusTooManyRequests, `{"error":"secret"}`, fault.RateLimited},
		{"provider error", http.StatusBadGateway, `{"error":"secret"}`, fault.Unavailable},
		{"invalid JSON", http.StatusOK, `not json`, fault.Unavailable},
		{"oversized response", http.StatusOK, strings.Repeat("x", (2<<20)+1), fault.Unavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			s := NewDeepSeekSearch("secret-key", server.Client())
			s.endpoint = server.URL
			_, err := s.Search(t.Context(), "query")
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("leaked response")
			}
		})
	}
}
func TestDeepSeekSearchTransportErrorDoesNotExposeEndpoint(t *testing.T) {
	s := NewDeepSeekSearch("secret-key", &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("request to https://api.deepseek.com failed with secret-key")
	})})
	_, err := s.Search(t.Context(), "query")
	if !errors.Is(err, fault.Unavailable) || strings.Contains(err.Error(), "deepseek.com") || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("transport error = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProviderCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := NewDeepSeekSearch("key", &http.Client{Timeout: time.Second})
	if _, err := s.Search(ctx, "query"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p, err := NewDeepSeek("key", &http.Client{Timeout: time.Second}, s, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Generate(ctx, planning.Input{Idea: "x"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConfiguredModelAndSearchLimits(t *testing.T) {
	calls := 0
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls > 1 {
			t.Errorf("model call %d exceeded configured limit", calls)
		}
		var req sdk.ChatCompletionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ToolChoice != "none" {
			t.Errorf("tool choice = %v; want none", req.ToolChoice)
		}
		completion(w, sdk.Message{Content: `{"reply":"ok","draft":null}`}, "stop")
	}, searchFunc(func(context.Context, string) ([]plan.Source, error) {
		t.Fatal("search called despite zero configured searches")
		return nil, nil
	}))
	ctx := usage.WithLimits(t.Context(), 1, 0)
	if _, err := p.Generate(ctx, planning.Input{Idea: "x"}); err != nil || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestPlanningRejectsMalformedTodos(t *testing.T) {
	for _, draft := range []string{
		`{"todos":[{"id":"x","kind":"unknown","subject":"budget","title":"确认预算","description":"","status":"pending","blocks_publish":true}]}`,
		`{"todos":[{"id":"x","kind":"information","subject":"budget","title":"补充预算","description":"","status":"pending"}]}`,
		`{"todos":[{"id":"x","kind":"information","subject":"budget","title":"补充预算","description":"","status":"pending","blocks_publish":null}]}`,
		`{"todos":null}`,
		`{"title":"missing todos"}`,
	} {
		t.Run(draft, func(t *testing.T) {
			p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
				completion(w, sdk.Message{Content: `{"reply":"收到","draft":` + draft + `}`}, "stop")
			}, nil)
			previous := &plan.Draft{Todos: []plan.Todo{{ID: "budget", Kind: plan.ConfirmationTodo, Subject: plan.BudgetSubject, Title: "确认预算", Status: plan.TodoPending, BlocksPublish: true}}}
			for _, prior := range []*plan.Draft{nil, previous} {
				if _, err := p.Generate(t.Context(), planning.Input{Idea: "出行", Draft: prior}); !errors.Is(err, fault.Unavailable) {
					t.Fatalf("malformed TODO accepted (previous draft=%v): %v", prior != nil, err)
				}
			}
		})
	}
}
