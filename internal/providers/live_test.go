//go:build live

package providers

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/planning"
)

// This explicit, billable check never substitutes a stub or skips missing credentials.
func TestLiveProviders(t *testing.T) {
	modelKey, searchKey := os.Getenv("DEEPSEEK_API_KEY"), os.Getenv("TAVILY_API_KEY")
	if modelKey == "" || searchKey == "" {
		t.Fatal("DEEPSEEK_API_KEY and TAVILY_API_KEY are required for live validation")
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	defer client.CloseIdleConnections()
	search := NewTavily(searchKey, client)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sources, err := search.Search(ctx, "杭州西湖风景区 官方 开放时间")
	if err != nil || len(sources) == 0 {
		t.Fatalf("live search failed: %v", err)
	}
	model, err := NewDeepSeek(modelKey, client, search, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	output, err := model.Generate(ctx, planning.Input{Idea: "两人明年1月2日在杭州一日游，不住宿，预算400元。请先调用 search_web 查询西湖官方开放信息，再回复，并提供草稿。"})
	if err != nil {
		t.Fatal(err)
	}
	if output.Reply == "" || output.Draft == nil || len(output.Draft.Sources) == 0 {
		t.Fatal("live model did not complete the search and draft flow")
	}
}
