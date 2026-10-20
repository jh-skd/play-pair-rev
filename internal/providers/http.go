// Package providers adapts model and search protocols to planning capabilities.
package providers

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
)

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// boundedHTTP protects SDK parsers that otherwise read unbounded response bodies.
// The caller owns the underlying client and its connection lifecycle.
type boundedHTTP struct{ client httpDoer }

func (c boundedHTTP) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > 2<<20 {
		return nil, fmt.Errorf("provider response exceeds limit")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}
