package api

import (
	"encoding/json"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/planning"
)

func TestGuidanceContractPreservesQuestionAndLegacyMessages(t *testing.T) {
	state := planning.State{Revision: 1, Messages: []planning.Message{
		{Role: "user", Content: "日本"},
		{Role: "assistant", Content: "先选时间", Question: &planning.Question{Kind: "date_range", Field: "dates", Title: "什么时候？", Options: []planning.Option{{Label: "下个月", Value: "下个月"}, {Label: "还没想好，让 AI 推荐", Value: "__recommend__"}}}},
	}}
	payload, err := json.Marshal(contractPlanning(state))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Messages []struct {
			Content  string             `json:"content"`
			Question *planning.Question `json:"question"`
		} `json:"messages"`
	}
	if err = json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Messages[0].Question != nil || decoded.Messages[1].Question == nil || decoded.Messages[1].Question.Options[1].Value != "__recommend__" {
		t.Fatalf("question not preserved: %s", payload)
	}
}
