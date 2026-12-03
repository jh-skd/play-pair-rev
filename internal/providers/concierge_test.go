package providers

import (
	"encoding/json"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	sdk "github.com/cohesion-org/deepseek-go"
	"net/http"
	"strings"
	"testing"
)

func TestConciergeCorrectsChineseQuestionsWithinBudget(t *testing.T) {
	calls := 0
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request sdk.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if calls == 1 {
			completion(w, sdk.Message{Content: `{"reply":"Let's plan.","question":{"kind":"single","field":"budget","title":"预算多少？","options":[{"label":"Flexible","value":"Flexible"}]},"draft":null}`}, "stop")
			return
		}
		if !strings.Contains(request.Messages[len(request.Messages)-1].Content, "English") {
			t.Error("no language correction")
		}
		completion(w, sdk.Message{Content: `{"reply":"How long would you like to stay?","draft":null}`}, "stop")
	}, nil)
	out, err := p.Generate(usage.WithLimits(t.Context(), 2, 0), planning.Input{Idea: "两个人想去广州"})
	if calls != 2 || err != nil || out.Reply != "How long would you like to stay?" {
		t.Fatalf("unexpected: %d %+v %v", calls, out, err)
	}
}
func TestConciergeDoesNotDisplayHanWhenBudgetIsSpent(t *testing.T) {
	count := 0
	p := modelServer(t, func(w http.ResponseWriter, r *http.Request) {
		count++
		completion(w, sdk.Message{Content: `{"reply":"当然可以","draft":null}`}, "stop")
	}, nil)
	out, err := p.Generate(usage.WithLimits(t.Context(), 1, 0), planning.Input{})
	if count != 1 || err == nil || out.Reply != "" {
		t.Fatalf("should fail closed: %d %+v %v", count, out, err)
	}
}
