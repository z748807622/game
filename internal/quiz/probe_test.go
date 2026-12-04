package quiz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeAISuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Fatalf("path = %q, want /models", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Fatalf("authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"deepseek-flash"},{"id":"deepseek-v4-pro"}]}`))
	}))
	defer server.Close()

	result := ProbeAI(context.Background(), AIConfig{
		APIKey:  "test-key",
		BaseURL: server.URL,
		Model:   "deepseek-flash",
	})
	if !result.OK || result.Err() != nil {
		t.Fatalf("result = %+v", result)
	}
	if !result.ModelFound || len(result.Models) != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestProbeAIModelNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-chat"}]}`))
	}))
	defer server.Close()

	result := ProbeAI(context.Background(), AIConfig{
		APIKey:  "test-key",
		BaseURL: server.URL,
		Model:   "deepseek-flash",
	})
	if !result.OK || result.ModelFound {
		t.Fatalf("result = %+v", result)
	}
}

func TestProbeAIUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid key"}}`))
	}))
	defer server.Close()

	result := ProbeAI(context.Background(), AIConfig{
		APIKey:  "bad-key",
		BaseURL: server.URL,
		Model:   "deepseek-flash",
	})
	if result.OK || result.Err() == nil {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Err().Error(), "401") {
		t.Fatalf("error = %v", result.Err())
	}
}

func TestProbeAIEmptyKey(t *testing.T) {
	result := ProbeAI(context.Background(), AIConfig{BaseURL: "http://127.0.0.1:1"})
	if result.OK || result.Err() == nil {
		t.Fatalf("result = %+v", result)
	}
}
