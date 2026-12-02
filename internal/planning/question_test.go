package planning

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

func TestGuidancePersistsWithMessageAndAddsRecommendation(t *testing.T) {
	repo := &memoryRepo{state: State{Revision: 1}}
	service := New(repo, generatorFunc(func(_ context.Context, in Input) (Output, error) {
		return Output{Reply: "不用着急，我们先选时间。", Question: &Question{Kind: "date_range", Field: "dates", Title: "什么时候出发？", Options: []Option{{Label: "只确定月份", Value: "我只确定月份，想再讨论"}}}}, nil
	}), time.Second)
	state, err := service.Discuss(context.Background(), "owner", "trip", 1, "我想去日本玩", nil)
	if err != nil {
		t.Fatal(err)
	}
	q := state.Messages[len(state.Messages)-1].Question
	if q == nil || q.Options[len(q.Options)-1].Value != "__recommend__" || state.Draft != nil {
		t.Fatalf("unexpected guidance: %+v", state)
	}
	saved, err := service.Get(context.Background(), "owner", "trip")
	if err != nil || saved.Messages[1].Question.Title != q.Title {
		t.Fatal("question lost on reload", err)
	}
	if _, err := service.Publish(context.Background(), "owner", "trip", state.Revision); !errors.Is(err, fault.Conflict) {
		t.Fatalf("question must not be publishable: %v", err)
	}
}

func TestGuidanceRejectsMalformedModelOutput(t *testing.T) {
	cases := []struct {
		name     string
		question Question
		draft    *plan.Draft
	}{
		{"unknown kind", Question{Kind: "html", Field: "dates", Title: "日期", Options: []Option{{Label: "a", Value: "a"}}}, nil},
		{"mismatched kind", Question{Kind: "single", Field: "dates", Title: "日期", Options: []Option{{Label: "a", Value: "a"}}}, nil},
		{"duplicate values", Question{Kind: "single", Field: "participants", Title: "人数", Options: []Option{{Label: "1", Value: "1"}, {Label: "one", Value: "1"}}}, nil},
		{"blank option", Question{Kind: "single", Field: "participants", Title: "人数", Options: []Option{{Label: "1", Value: " "}}}, nil},
		{"draft with question", Question{Kind: "single", Field: "participants", Title: "人数", Options: []Option{{Label: "1", Value: "1"}}}, &plan.Draft{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &memoryRepo{state: State{Revision: 1}}
			service := New(repo, generatorFunc(func(context.Context, Input) (Output, error) {
				return Output{Reply: "选一下", Question: &tc.question, Draft: tc.draft}, nil
			}), time.Second)
			_, err := service.Discuss(context.Background(), "owner", "trip", 1, "日本", nil)
			if !errors.Is(err, fault.Unavailable) {
				t.Fatalf("expected unavailable, got %v", err)
			}
			if len(repo.state.Messages) != 1 || repo.state.Messages[0].Role != "user" {
				t.Fatal("invalid response persisted")
			}
		})
	}
}

func TestRecommendationAlwaysLastAndUnique(t *testing.T) {
	q := &Question{Kind: "single", Field: "participants", Title: "人数", Options: []Option{{Label: "model label", Value: "__recommend__"}, {Label: "两人", Value: "两人"}, {Label: "again", Value: "__recommend__"}}}
	if err := prepareQuestion(q); err != nil {
		t.Fatal(err)
	}
	if len(q.Options) != 2 || q.Options[1].Label != "Recommend an option for me" {
		t.Fatalf("%+v", q.Options)
	}
}
