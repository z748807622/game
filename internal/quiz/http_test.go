package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	svc := NewService(MustLoadFixed())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/quiz/categories", svc.Categories)
	mux.HandleFunc("POST /api/quiz/questions", svc.Questions)
	return httptest.NewServer(mux)
}

func TestCategoriesHTTP(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/quiz/categories")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var body struct {
		Categories []Category `json:"categories"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Categories) != 6 {
		t.Fatalf("categories = %d, want 6", len(body.Categories))
	}
}

func TestQuestionsHTTP(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	payload := `{"category":"科学","count":5,"excludeIds":["science-001"],"room":"K7QF"}`
	resp, err := http.Post(ts.URL+"/api/quiz/questions", "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body questionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Questions) != 5 {
		t.Fatalf("questions = %d, want 5", len(body.Questions))
	}
	for _, q := range body.Questions {
		if q.ID == "science-001" {
			t.Fatal("excluded question returned")
		}
		if q.Answer == "" || q.Explain == "" {
			t.Fatalf("host payload missing answer/explain: %+v", q)
		}
	}
}

func TestQuestionsHTTPUnknownCategory(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/quiz/questions", "application/json", strings.NewReader(`{"category":"不存在"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	var body map[string]struct {
		Code       string   `json:"code"`
		Categories []string `json:"categories"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["error"].Code != "CATEGORY_NOT_FOUND" || len(body["error"].Categories) != 6 {
		t.Fatalf("error body = %+v", body)
	}
}

func TestQuestionsHTTPBadRequests(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	cases := []struct {
		name   string
		method string
		body   string
		status int
	}{
		{"empty category", http.MethodPost, `{"category":"  "}`, http.StatusBadRequest},
		{"bad json", http.MethodPost, `{`, http.StatusBadRequest},
		{"wrong method", http.MethodGet, ``, http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		req, err := http.NewRequest(tc.method, ts.URL+"/api/quiz/questions", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.name, resp.StatusCode, tc.status)
		}
	}
}

func TestQuestionsHTTPCategoryLengthLimit(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	post := func(category string) *http.Response {
		t.Helper()
		payload := `{"category":"` + category + `"}`
		resp, err := http.Post(ts.URL+"/api/quiz/questions", "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatalf("POST: %v", err)
		}
		return resp
	}

	// 200 个字符通过长度校验；固定题库没有该分类，因此返回 404。
	resp := post(strings.Repeat("题", 200))
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("200-char category status = %d, want 404 (length check passed)", resp.StatusCode)
	}

	// 201 个字符被拒绝。
	resp = post(strings.Repeat("题", 201))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("201-char category status = %d, want 400", resp.StatusCode)
	}
	var body map[string]struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["error"].Code != "BAD_CATEGORY" {
		t.Fatalf("error code = %q, want BAD_CATEGORY", body["error"].Code)
	}
}

type unavailableProvider struct{}

func (unavailableProvider) Categories(context.Context) []Category { return nil }

func (unavailableProvider) Questions(context.Context, Request) ([]Question, int, error) {
	return nil, 0, &UnavailableError{Err: errors.New("deepseek down")}
}

func TestQuestionsHTTPUnavailable(t *testing.T) {
	svc := NewService(unavailableProvider{})
	req := httptest.NewRequest(http.MethodPost, "/api/quiz/questions", strings.NewReader(`{"category":"唐诗"}`))
	rec := httptest.NewRecorder()
	svc.Questions(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var body map[string]struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["error"].Code != "AI_UNAVAILABLE" {
		t.Fatalf("code = %q", body["error"].Code)
	}
}
