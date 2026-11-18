package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
)

const pixabayEndpoint = "https://pixabay.com/api/"

type Pixabay struct {
	endpoint string
	key      string
	json     httpDoer
	raw      httpDoer
}

func NewPixabay(key string, client *http.Client) *Pixabay {
	if client == nil {
		client = &http.Client{}
	}
	jsonClient := *client
	jsonClient.Timeout = 8 * time.Second
	jsonClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rawClient := *client
	rawClient.Timeout = 10 * time.Second
	rawClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Pixabay{endpoint: pixabayEndpoint, key: key, json: boundedHTTP{client: &jsonClient}, raw: &rawClient}
}

type pixabayResponse struct {
	Hits []struct {
		ID            int    `json:"id"`
		PageURL       string `json:"pageURL"`
		Tags          string `json:"tags"`
		LargeImageURL string `json:"largeImageURL"`
		WebformatURL  string `json:"webformatURL"`
		ImageWidth    int    `json:"imageWidth"`
		ImageHeight   int    `json:"imageHeight"`
		User          string `json:"user"`
	} `json:"hits"`
}

func (p *Pixabay) Search(ctx context.Context, query media.Query) ([]media.Image, error) {
	if strings.TrimSpace(p.key) == "" {
		return nil, fault.Unavailable
	}
	text := query.Text
	if query.LocalQuery != "" {
		text = query.LocalQuery
	}
	// Pixabay rejects per_page below 3 even when the caller only needs one image.
	perPage := query.Limit
	if perPage < 3 {
		perPage = 3
	}
	params := url.Values{
		"key": {p.key}, "q": {text}, "image_type": {"photo"},
		"orientation": {"horizontal"}, "per_page": {fmt.Sprint(perPage)}, "safesearch": {"true"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.json.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pixabay request: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pixabay status %d: %w", resp.StatusCode, fault.Unavailable)
	}
	var result pixabayResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fault.Unavailable
	}
	images := make([]media.Image, 0, len(result.Hits))
	for _, hit := range result.Hits {
		upstream := hit.LargeImageURL
		if upstream == "" {
			upstream = hit.WebformatURL
		}
		if upstream == "" || hit.PageURL == "" {
			continue
		}
		author := strings.TrimSpace(hit.User)
		if author == "" {
			author = "Pixabay"
		}
		images = append(images, media.Image{
			UpstreamURL: upstream, SourcePageURL: hit.PageURL, Source: "pixabay",
			MatchKind: media.MatchPixabaySearch, Author: author, License: "Pixabay Content License",
			LicenseURL: "https://pixabay.com/service/license-summary/", Title: strings.TrimSpace(hit.Tags),
			Width: hit.ImageWidth, Height: hit.ImageHeight,
		})
		if len(images) == query.Limit {
			break
		}
	}
	return images, nil
}

func (p *Pixabay) Fetch(ctx context.Context, upstream string) ([]byte, string, error) {
	parsed, err := url.Parse(upstream)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || (parsed.Host != "pixabay.com" && parsed.Host != "cdn.pixabay.com") {
		return nil, "", fault.Invalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", fault.Invalid
	}
	req.Header.Set("User-Agent", mediaUserAgent)
	resp, err := p.raw.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch image: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, "", fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fault.Unavailable
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, "", fault.Unavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("read image: %w: %w", fault.Unavailable, ctx.Err())
	}
	if len(data) == 0 || len(data) > maxImageBytes {
		return nil, "", fault.Unavailable
	}
	return data, contentType, nil
}
