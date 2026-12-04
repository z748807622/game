package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func aiTestContent(count int) string {
	questions := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		questions = append(questions, map[string]any{
			"category": "历史",
			"prompt":   fmt.Sprintf("第 %d 题：中国古代四大发明不包括以下哪一项？", i+1),
			"options": []map[string]string{
				{"id": "A", "text": "造纸术"},
				{"id": "B", "text": "印刷术"},
				{"id": "C", "text": "指南针"},
				{"id": "D", "text": "火药"},
			},
			"answer":  "C",
			"explain": "中国古代四大发明包括造纸术、印刷术、指南针和火药。",
		})
	}
	raw, _ := json.Marshal(map[string]any{"questions": questions})
	return string(raw)
}

func writeAIResponse(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"choices": []any{
			map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"content": content},
			},
		},
		"usage": map[string]any{
			"prompt_tokens":     100,
			"completion_tokens": 200,
			"total_tokens":      300,
		},
	}); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}

func newAITestProvider(t *testing.T, handler http.HandlerFunc) (*DeepSeekProvider, *int32) {
	t.Helper()
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return newDeepSeekProvider(AIConfig{
		Enabled:        true,
		APIKey:         "test-key",
		BaseURL:        server.URL,
		Model:          "deepseek-flash",
		Timeout:        3 * time.Second,
		MaxConcurrency: 2,
		MaxCount:       10,
	}), &calls
}

func TestDeepSeekProviderGeneratesAndNormalizes(t *testing.T) {
	provider, calls := newAITestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Fatalf("authorization = %q", got)
		}

		var body aiChatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Model != "deepseek-flash" {
			t.Fatalf("model = %q", body.Model)
		}
		if body.ResponseFormat.Type != "json_object" {
			t.Fatalf("response_format = %+v", body.ResponseFormat)
		}
		if body.Thinking.Type != "disabled" {
			t.Fatalf("thinking = %+v", body.Thinking)
		}
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" {
			t.Fatalf("messages = %+v", body.Messages)
		}
		if !strings.Contains(strings.ToLower(body.Messages[0].Content), "json") {
			t.Fatal("system prompt must mention JSON")
		}
		if !strings.Contains(body.Messages[0].Content, "category") {
			t.Fatal("system prompt must instruct the model to use category")
		}

		var user aiUserPrompt
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &user); err != nil {
			t.Fatalf("decode user prompt: %v", err)
		}
		if user.Category != "历史" || user.Count != 10 {
			t.Fatalf("user prompt = %+v", user)
		}
		writeAIResponse(t, w, aiTestContent(10))
	})

	questions, remaining, err := provider.Questions(context.Background(), Request{
		Category: "历史",
		Count:    10,
	})
	if err != nil {
		t.Fatalf("Questions: %v", err)
	}
	if len(questions) != 10 || remaining != 10 {
		t.Fatalf("got %d questions, remaining %d", len(questions), remaining)
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}

	ids := make(map[string]struct{}, len(questions))
	for _, question := range questions {
		if question.Category != "历史" {
			t.Fatalf("category = %q", question.Category)
		}
		if !strings.HasPrefix(question.ID, "ai-") {
			t.Fatalf("id = %q", question.ID)
		}
		if _, dup := ids[question.ID]; dup {
			t.Fatalf("duplicate id %q", question.ID)
		}
		ids[question.ID] = struct{}{}
		if len(question.Options) != 4 {
			t.Fatalf("options = %d", len(question.Options))
		}
		correct := ""
		for _, option := range question.Options {
			if option.ID == question.Answer {
				correct = option.Text
			}
		}
		if correct != "指南针" {
			t.Fatalf("answer %s points to %q, want 指南针", question.Answer, correct)
		}
	}
}

func TestDeepSeekProviderRetriesValidationFailure(t *testing.T) {
	var sawRepair bool
	var attempt int32
	provider, calls := newAITestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var body aiChatRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Messages) == 3 {
			sawRepair = true
		}
		if atomic.AddInt32(&attempt, 1) == 1 {
			writeAIResponse(t, w, aiTestContent(9))
			return
		}
		writeAIResponse(t, w, aiTestContent(10))
	})

	questions, _, err := provider.Questions(context.Background(), Request{Category: "历史", Count: 10})
	if err != nil {
		t.Fatalf("Questions: %v", err)
	}
	if len(questions) != 10 {
		t.Fatalf("questions = %d", len(questions))
	}
	if !sawRepair {
		t.Fatal("second attempt should include repair feedback")
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestHybridProviderFallsBackToFixedBank(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
	}))
	defer server.Close()

	provider := NewProvider(MustLoadFixed(), AIConfig{
		Enabled:        true,
		APIKey:         "test-key",
		BaseURL:        server.URL,
		Timeout:        time.Second,
		MaxConcurrency: 2,
		MaxCount:       10,
	})

	questions, _, err := provider.Questions(context.Background(), Request{Category: "历史", Count: 10})
	if err != nil {
		t.Fatalf("fixed fallback: %v", err)
	}
	if len(questions) != 10 {
		t.Fatalf("fallback questions = %d", len(questions))
	}
	for _, question := range questions {
		if strings.HasPrefix(question.ID, "ai-") {
			t.Fatalf("expected fixed question, got %s", question.ID)
		}
	}

	_, _, err = provider.Questions(context.Background(), Request{Category: "唐诗", Count: 10})
	var unavailable *UnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("custom category error = %v, want UnavailableError", err)
	}
	if got := atomic.LoadInt32(&calls); got != 4 {
		t.Fatalf("calls = %d, want 4 (two attempts per request)", got)
	}
}

func TestNewProviderDisabledUsesFixed(t *testing.T) {
	fixed := MustLoadFixed()
	provider := NewProvider(fixed, AIConfig{Enabled: false, APIKey: "test-key"})
	if _, ok := provider.(*FixedProvider); !ok {
		t.Fatalf("provider = %T, want *FixedProvider", provider)
	}
	provider = NewProvider(fixed, AIConfig{Enabled: true})
	if _, ok := provider.(*FixedProvider); !ok {
		t.Fatalf("provider without key = %T, want *FixedProvider", provider)
	}
}

func TestHybridProviderMarksCategoriesAsAI(t *testing.T) {
	provider := NewProvider(MustLoadFixed(), AIConfig{
		Enabled: true,
		APIKey:  "test-key",
		BaseURL: "http://127.0.0.1:1",
	})
	categories := provider.Categories(context.Background())
	if len(categories) != 6 {
		t.Fatalf("categories = %d", len(categories))
	}
	for _, category := range categories {
		if category.Source != "ai" {
			t.Fatalf("category %q source = %q", category.Name, category.Source)
		}
	}
}

func TestNormalizeAIQuestion(t *testing.T) {
	base := aiQuestion{
		Category: "历史",
		Prompt:   "中国古代四大发明中，哪一项与航海方向判断关系最密切？",
		Options: []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}{
			{ID: "A", Text: "造纸术"},
			{ID: "B", Text: "印刷术"},
			{ID: "C", Text: "指南针"},
			{ID: "D", Text: "火药"},
		},
		Answer:  "C",
		Explain: "指南针用于航海方向判断，是中国古代四大发明之一。",
	}

	question, err := normalizeAIQuestion(base, "历史")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(question.Options) != 4 {
		t.Fatalf("options = %d", len(question.Options))
	}
	correct := ""
	for _, option := range question.Options {
		if option.ID == question.Answer {
			correct = option.Text
		}
	}
	if correct != "指南针" {
		t.Fatalf("answer %s -> %q", question.Answer, correct)
	}
	if !strings.HasPrefix(question.ID, "ai-") {
		t.Fatalf("id = %q", question.ID)
	}

	dup := base
	dup.Options = append([]struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}(nil), base.Options...)
	dup.Options[1].Text = "造纸术"
	if _, err := normalizeAIQuestion(dup, "历史"); err == nil {
		t.Fatal("duplicate option text should fail")
	}

	badAnswer := base
	badAnswer.Answer = "Z"
	if _, err := normalizeAIQuestion(badAnswer, "历史"); err == nil {
		t.Fatal("unknown answer should fail")
	}
}

func TestFilterExcluded(t *testing.T) {
	questions := []Question{
		{ID: "ai-a", Prompt: "A"},
		{ID: "ai-b", Prompt: "B"},
		{ID: "ai-c", Prompt: "C"},
	}
	out := filterExcluded(questions, []string{"ai-a", "ai-c"})
	if len(out) != 1 || out[0].ID != "ai-b" {
		t.Fatalf("filtered = %+v", out)
	}
	if len(questions) != 3 {
		t.Fatal("source questions mutated")
	}
}

func TestAIConfigDefaults(t *testing.T) {
	cfg := AIConfig{}
	cfg.normalize()
	if cfg.MaxCount != 15 {
		t.Fatalf("MaxCount = %d, want 15", cfg.MaxCount)
	}
	if cfg.Model != "deepseek-flash" {
		t.Fatalf("Model = %q", cfg.Model)
	}
}
