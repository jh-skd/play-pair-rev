package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

const myMemoryEndpoint = "https://api.mymemory.translated.net/get"

// MyMemoryTranslator gives geocoders and image sources a target-language query
// for local-language place names. It is a translation hint only, never a
// source of coordinates.
type MyMemoryTranslator struct {
	endpoint string
	client   httpDoer
	mu       sync.Mutex
	cache    map[string]string
}

func NewMyMemoryTranslator(client *http.Client) *MyMemoryTranslator {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 12 * time.Second
	return &MyMemoryTranslator{endpoint: myMemoryEndpoint, client: boundedHTTP{client: &cloned}, cache: map[string]string{}}
}

type myMemoryResponse struct {
	ResponseData struct {
		TranslatedText string `json:"translatedText"`
	} `json:"responseData"`
	ResponseStatus int `json:"responseStatus"`
}

func (t *MyMemoryTranslator) Translate(ctx context.Context, text, from, to string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 80 {
		return "", fault.Invalid
	}
	if from != "zh" || (to != "en" && to != "ja") {
		return "", fault.Invalid
	}
	key := from + "\x00" + to + "\x00" + text
	t.mu.Lock()
	if cached, ok := t.cache[key]; ok {
		t.mu.Unlock()
		return cached, nil
	}
	t.mu.Unlock()
	params := url.Values{"q": {text}, "langpair": {from + "-CN|" + to}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return "", fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("translation request: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return "", fault.Unavailable
	}
	var result myMemoryResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fault.Unavailable
	}
	translated := strings.TrimSpace(result.ResponseData.TranslatedText)
	if result.ResponseStatus != 200 || translated == "" || (to == "en" && containsHan(translated)) {
		return "", fault.Unavailable
	}
	t.mu.Lock()
	if len(t.cache) >= 512 {
		for cacheKey := range t.cache {
			delete(t.cache, cacheKey)
			break
		}
	}
	t.cache[key] = translated
	t.mu.Unlock()
	return translated, nil
}
