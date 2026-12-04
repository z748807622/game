package quiz

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Service 暴露题库的 HTTP 接口，供房主浏览器拉分类和题目。
type Service struct {
	provider Provider
}

func NewService(provider Provider) *Service {
	return &Service{provider: provider}
}

type questionsResponse struct {
	Questions []Question `json:"questions"`
	Remaining int        `json:"remaining"`
}

type errorBody struct {
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Categories []string `json:"categories,omitempty"`
}

// Categories 处理 GET /api/quiz/categories。
func (s *Service) Categories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 GET", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"categories": s.provider.Categories(r.Context()),
	})
}

// Questions 处理 POST /api/quiz/questions。
func (s *Service) Questions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 POST", nil)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req Request
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "请求体不是合法 JSON", nil)
		return
	}
	if strings.TrimSpace(req.Category) == "" {
		writeError(w, http.StatusBadRequest, "BAD_CATEGORY", "分类不能为空", nil)
		return
	}
	if utf8.RuneCountInString(req.Category) > 200 {
		writeError(w, http.StatusBadRequest, "BAD_CATEGORY", "分类不能超过 200 个字符", nil)
		return
	}
	if len(req.ExcludeIDs) > 200 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "excludeIds 过多", nil)
		return
	}

	questions, remaining, err := s.provider.Questions(r.Context(), req)
	if err != nil {
		var categoryErr *CategoryError
		if errors.As(err, &categoryErr) {
			writeError(w, http.StatusNotFound, "CATEGORY_NOT_FOUND", "未知分类："+categoryErr.Category, categoryErr.Categories)
			return
		}
		var unavailableErr *UnavailableError
		if errors.As(err, &unavailableErr) {
			writeError(w, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "AI 出题暂时不可用，请稍后重试", nil)
			return
		}
		writeError(w, http.StatusInternalServerError, "PROVIDER_ERROR", "题库暂时不可用", nil)
		return
	}
	writeJSON(w, http.StatusOK, questionsResponse{Questions: questions, Remaining: remaining})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string, categories []string) {
	writeJSON(w, status, map[string]any{
		"error": errorBody{Code: code, Message: message, Categories: categories},
	})
}
