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
	"unicode/utf8"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

const maxSearchQueryRunes = 128

type Searcher interface {
	Search(context.Context, string) ([]plan.Source, error)
}

type DeepSeekSearch struct {
	key      string
	endpoint string
	client   httpDoer
}

func NewDeepSeekSearch(key string, client *http.Client) *DeepSeekSearch {
	return &DeepSeekSearch{
		key:      key,
		endpoint: "https://api.deepseek.com/v1/tools/search",
		client:   boundedHTTP{client},
	}
}

func (s *DeepSeekSearch) Search(ctx context.Context, query string) ([]plan.Source, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > maxSearchQueryRunes {
		return nil, fault.Invalid
	}
	body, err := json.Marshal(struct {
		Query       string `json:"query"`
		Count       int    `json:"count"`
		NeedContent bool   `json:"need_content"`
	}{query, 5, true})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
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
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search HTTP %d: %w", resp.StatusCode, fault.Unavailable)
	}
	var result struct {
		Results []struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Summary string `json:"summary"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("search response JSON: %w", fault.Unavailable)
	}
	retrievedAt := time.Now().UTC()
	sources := make([]plan.Source, 0, 5)
	for _, r := range result.Results {
		u, err := url.Parse(r.URL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || len(r.URL) > 2048 {
			continue
		}
		excerpt := r.Content
		if strings.TrimSpace(excerpt) == "" {
			excerpt = r.Summary
		}
		sources = append(sources, plan.Source{
			URL:         r.URL,
			Title:       truncate(r.Title, 500),
			Excerpt:     truncate(excerpt, 3000),
			RetrievedAt: retrievedAt,
		})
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
