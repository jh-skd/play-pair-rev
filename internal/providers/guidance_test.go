package providers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/planning"
	sdk "github.com/cohesion-org/deepseek-go"
)

func TestModelPromptTreatsGenerationRequestAsCompleteDraft(t *testing.T) {
	var prompt string
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		var req sdk.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		prompt = req.Messages[0].Content
		completion(w, sdk.Message{Content: `{"reply":"正在生成","draft":null}`}, "stop")
	}, nil)
	if _, err := p.Generate(t.Context(), planning.Input{Idea: "我想去日本玩", Messages: []planning.Message{{Role: "user", Content: "先生成"}}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"先生成", "Never ask the same question again", "complete draft"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
}

func TestModelGuidanceQuestionWithoutDraft(t *testing.T) {
	p := modelServer(t, func(w http.ResponseWriter, _ *http.Request) {
		completion(w, sdk.Message{Content: `{"reply":"我们先确定时间，不着急。","draft":null,"question":{"kind":"date_range","field":"dates","title":"什么时候去日本？","options":[{"label":"只确定月份","value":"只确定月份"},{"label":"AI 推荐","value":"__recommend__"}]}}`}, "stop")
	}, nil)
	out, err := p.Generate(t.Context(), planning.Input{Today: "2026-11-12", Idea: "我想去日本玩"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Draft != nil || out.Question == nil || out.Question.Kind != "date_range" || len(out.Question.Options) != 2 {
		t.Fatalf("unexpected output: %+v", out)
	}
}
