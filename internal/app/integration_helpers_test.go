//go:build integration

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func integrationRequester(
	t *testing.T,
	handler http.Handler,
) func(string, string, string, string, int, any) {
	t.Helper()

	return func(method, path, token, body string, status int, target any) {
		t.Helper()

		request := httptest.NewRequest(
			method, path, strings.NewReader(body),
		).WithContext(t.Context())
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}

		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		if response.Code != status {
			t.Fatalf("%s %s: expected %d, got %d: %s",
				method, path, status, response.Code, response.Body)
		}
		if target != nil {
			if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
				t.Fatal(err)
			}
		}
	}
}
