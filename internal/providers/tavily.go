package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type Searcher interface {
	Search(context.Context, string) ([]plan.Source, error)
}
type Tavily struct {
	key      string
	endpoint string
	client   httpDoer
}

func NewTavily(key string, client *http.Client) *Tavily {
	return &Tavily{key: key, endpoint: "https://api.tavily.com/search", client: boundedHTTP{client}}
}
func (s *Tavily) Search(ctx context.Context, query string) ([]plan.Source, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 500 {
		return nil, fault.Invalid
	}
	body, err := json.Marshal(struct {
		Query  string `json:"query"`
		Depth  string `json:"search_depth"`
		Max    int    `json:"max_results"`
		Answer bool   `json:"include_answer"`
	}{query, "basic", 5, false})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", s.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, fault.RateLimited) {
			return nil, fault.RateLimited
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("search canceled: %w: %w", fault.Unavailable, ctx.Err())
		}
		return nil, fmt.Errorf("search request failed: %w", fault.Unavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return nil, fault.RateLimited
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("search HTTP %d: %w", resp.StatusCode, fault.Unavailable)
	}
	var result struct {
		Results []struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("search response JSON: %w", fault.Unavailable)
	}
	sources := make([]plan.Source, 0, 5)
	for _, r := range result.Results {
		u, err := url.Parse(r.URL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || len(r.URL) > 2048 {
			continue
		}
		sources = append(sources, plan.Source{URL: r.URL, Title: truncate(r.Title, 500), Excerpt: truncate(r.Content, 3000), RetrievedAt: time.Now().UTC()})
		if len(sources) == 5 {
			break
		}
	}
	return sources, nil
}
func truncate(s string, limit int) string {
	r := []rune(s)
	if len(r) > limit {
		return string(r[:limit])
	}
	return s
}
