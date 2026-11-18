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

const pexelsEndpoint = "https://api.pexels.com"

type Pexels struct {
	endpoint string
	key      string
	json     httpDoer
	raw      httpDoer
}

func NewPexels(key string, client *http.Client) *Pexels {
	if client == nil {
		client = &http.Client{}
	}
	jsonClient := *client
	jsonClient.Timeout = 8 * time.Second
	jsonClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rawClient := *client
	rawClient.Timeout = 10 * time.Second
	rawClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Pexels{endpoint: pexelsEndpoint, key: key, json: boundedHTTP{client: &jsonClient}, raw: &rawClient}
}

type pexelsResponse struct {
	Photos []struct {
		ID           int    `json:"id"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		URL          string `json:"url"`
		Photographer string `json:"photographer"`
		Alt          string `json:"alt"`
		Src          struct {
			Large2X string `json:"large2x"`
			Large   string `json:"large"`
			Medium  string `json:"medium"`
		} `json:"src"`
	} `json:"photos"`
}

func (p *Pexels) Search(ctx context.Context, query media.Query) ([]media.Image, error) {
	if strings.TrimSpace(p.key) == "" {
		return nil, fault.Unavailable
	}
	text := query.Text
	if query.LocalQuery != "" {
		text = query.LocalQuery
	}
	params := url.Values{"query": {text}, "per_page": {fmt.Sprint(query.Limit)}, "orientation": {"landscape"}, "size": {"large"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint+"/v1/search?"+params.Encode(), nil)
	if err != nil {
		return nil, fault.Invalid
	}
	req.Header.Set("Authorization", p.key)
	req.Header.Set("Accept", "application/json")
	resp, err := p.json.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pexels request: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fault.Unavailable
	}
	var result pexelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fault.Unavailable
	}
	images := make([]media.Image, 0, len(result.Photos))
	for _, photo := range result.Photos {
		upstream := photo.Src.Large2X
		if upstream == "" {
			upstream = photo.Src.Large
		}
		if upstream == "" || photo.URL == "" {
			continue
		}
		author := strings.TrimSpace(photo.Photographer)
		if author == "" {
			author = "Pexels"
		}
		images = append(images, media.Image{
			UpstreamURL: upstream, SourcePageURL: photo.URL, Source: "pexels",
			MatchKind: media.MatchPexelsSearch, Author: author, License: "Pexels License",
			LicenseURL: "https://www.pexels.com/license/", Title: strings.TrimSpace(photo.Alt),
			Width: photo.Width, Height: photo.Height,
		})
	}
	return images, nil
}

func (p *Pexels) Fetch(ctx context.Context, upstream string) ([]byte, string, error) {
	parsed, err := url.Parse(upstream)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Host != "images.pexels.com" {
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
