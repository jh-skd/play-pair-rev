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
		completion(w, sdk.Message{Content: `{"reply":"I can draft that.","draft":null}`}, "stop")
	}, nil)
	if _, err := p.Generate(t.Context(), planning.Input{Idea: "我想去日本玩", Messages: []planning.Message{{Role: "user", Content: "先生成"}}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"British English", "先生成", "Never ask the same question again", "complete draft"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
}

func TestModelGuidanceQuestionWithoutDraft(t *testing.T) {
	p := modelServer(t, func(w http.ResponseWriter, _ *http.Request) {
		completion(w, sdk.Message{Content: `{"reply":"Let us start with your dates.","draft":null,"question":{"kind":"date_range","field":"dates","title":"When will you travel to Japan?","options":[{"label":"I only know the month","value":"I only know the month"},{"label":"Recommend for me","value":"__recommend__"}]}}`}, "stop")
	}, nil)
	out, err := p.Generate(t.Context(), planning.Input{Today: "2026-11-12", Idea: "我想去日本玩"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Draft != nil || out.Question == nil || out.Question.Kind != "date_range" || len(out.Question.Options) != 2 {
		t.Fatalf("unexpected output: %+v", out)
	}
}
