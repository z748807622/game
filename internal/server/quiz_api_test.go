package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"relay/internal/quiz"
)

func TestQuizAPIWithoutStatic(t *testing.T) {
	srv := New(Config{}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	assertQuizRoutes(t, ts.URL)
}

func TestQuizAPIWithStatic(t *testing.T) {
	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>demo</html>")},
	}
	srv := New(Config{}, static)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	assertQuizRoutes(t, ts.URL)

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", resp.StatusCode)
	}
}

func assertQuizRoutes(t *testing.T, base string) {
	t.Helper()

	resp, err := http.Get(base + "/api/quiz/categories")
	if err != nil {
		t.Fatalf("GET categories: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("categories status = %d, want 200", resp.StatusCode)
	}
	var categories struct {
		Categories []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"categories"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&categories); err != nil {
		t.Fatalf("decode categories: %v", err)
	}
	if len(categories.Categories) != 6 {
		t.Fatalf("categories = %d, want 6", len(categories.Categories))
	}

	body := `{"category":"历史","count":5}`
	resp2, err := http.Post(base+"/api/quiz/questions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST questions: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("questions status = %d, want 200", resp2.StatusCode)
	}
	var questions struct {
		Questions []struct {
			ID     string `json:"id"`
			Answer string `json:"answer"`
		} `json:"questions"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&questions); err != nil {
		t.Fatalf("decode questions: %v", err)
	}
	if len(questions.Questions) != 5 {
		t.Fatalf("questions = %d, want 5", len(questions.Questions))
	}
	for _, q := range questions.Questions {
		if q.ID == "" || q.Answer == "" {
			t.Fatalf("bad question: %+v", q)
		}
	}
}

func TestQuizQuestionsRateLimit(t *testing.T) {
	srv := New(Config{}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	post := func() *http.Response {
		t.Helper()
		resp, err := http.Post(
			ts.URL+"/api/quiz/questions",
			"application/json",
			strings.NewReader(`{"category":"历史","count":5}`),
		)
		if err != nil {
			t.Fatalf("POST: %v", err)
		}
		return resp
	}

	first := post()
	first.Body.Close()
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d, want 200", first.StatusCode)
	}

	limited := post()
	defer limited.Body.Close()
	if limited.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", limited.StatusCode)
	}
	if got := limited.Header.Get("Retry-After"); got != "20" {
		t.Fatalf("Retry-After = %q, want 20", got)
	}
	var body map[string]struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(limited.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["error"].Code != "RATE_LIMITED" {
		t.Fatalf("code = %q", body["error"].Code)
	}
	if !strings.Contains(body["error"].Message, "20 秒内只能调用一次") {
		t.Fatalf("message = %q", body["error"].Message)
	}
}

func TestQuizQuestionsRateLimitRecovers(t *testing.T) {
	srv := New(Config{QuizInterval: 80 * time.Millisecond}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	post := func() int {
		t.Helper()
		resp, err := http.Post(
			ts.URL+"/api/quiz/questions",
			"application/json",
			strings.NewReader(`{"category":"历史","count":5}`),
		)
		if err != nil {
			t.Fatalf("POST: %v", err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if got := post(); got != http.StatusOK {
		t.Fatalf("first status = %d, want 200", got)
	}
	if got := post(); got != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", got)
	}
	time.Sleep(120 * time.Millisecond)
	if got := post(); got != http.StatusOK {
		t.Fatalf("third status = %d, want 200", got)
	}
}

func TestQuizAPIWithAIProvider(t *testing.T) {
	fakeAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode AI request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		count := 10
		if len(req.Messages) > 1 {
			var prompt struct {
				Count int `json:"count"`
			}
			if err := json.Unmarshal([]byte(req.Messages[1].Content), &prompt); err == nil && prompt.Count > 0 {
				count = prompt.Count
			}
		}
		questions := make([]map[string]any, 0, count)
		for i := 0; i < count; i++ {
			questions = append(questions, map[string]any{
				"category": "唐诗",
				"prompt":   fmt.Sprintf("第 %d 题：下列哪一句是李白的诗句？", i+1),
				"options": []map[string]string{
					{"id": "A", "text": "床前明月光"},
					{"id": "B", "text": "春眠不觉晓"},
					{"id": "C", "text": "白日依山尽"},
					{"id": "D", "text": "红豆生南国"},
				},
				"answer":  "A",
				"explain": "“床前明月光”出自李白的《静夜思》。",
			})
		}
		content, _ := json.Marshal(map[string]any{"questions": questions})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"finish_reason": "stop",
					"message":       map[string]any{"content": string(content)},
				},
			},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20, "total_tokens": 30},
		})
	}))
	defer fakeAI.Close()

	srv := New(Config{QuizAI: quiz.AIConfig{
		Enabled:        true,
		APIKey:         "test-key",
		BaseURL:        fakeAI.URL,
		Model:          "deepseek-flash",
		Timeout:        3 * time.Second,
		MaxConcurrency: 2,
		MaxCount:       10,
	}}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Post(
		ts.URL+"/api/quiz/questions",
		"application/json",
		strings.NewReader(`{"category":"唐诗","count":10}`),
	)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		Questions []struct {
			ID string `json:"id"`
		} `json:"questions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Questions) != 10 {
		t.Fatalf("questions = %d, want 10", len(body.Questions))
	}
	for _, question := range body.Questions {
		if !strings.HasPrefix(question.ID, "ai-") {
			t.Fatalf("id = %q, want ai- prefix", question.ID)
		}
	}
}
