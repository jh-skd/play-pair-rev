package db

import (
	"encoding/json"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/planning"
)

func TestGuidanceStorageRoundTrip(t *testing.T) {
	state := planning.State{Messages: []planning.Message{{Role: "assistant", Content: "选日期", Question: &planning.Question{Kind: "date_range", Field: "dates", Title: "何时出发", Options: []planning.Option{{Label: "推荐", Value: "__recommend__"}}}}}}
	data, err := encodePlanning(state)
	if err != nil {
		t.Fatal(err)
	}
	var stored storedPlanning
	if err = json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Messages[0].Question == nil || stored.Messages[0].Question.Title != "何时出发" {
		t.Fatal("question lost in stored JSON")
	}
	// Existing rows lack the new optional field and must still decode.
	stored = storedPlanning{}
	if err = json.Unmarshal([]byte(`{"messages":[{"role":"assistant","content":"旧记录"}],"draft":null,"confirmed_assumptions":[]}`), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Messages[0].Question != nil {
		t.Fatal("legacy row must not invent a question")
	}
}
