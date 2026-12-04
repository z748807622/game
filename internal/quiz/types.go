// Package quiz 提供知识抢答的固定题库与出题 HTTP 接口。
//
// 这里只负责“给房主一组题目”；对局计时、判分、公布都由房主浏览器完成，
// 现有中继协议与 room actor 不参与 quiz 业务。
package quiz

import "context"

// Option 是四个选项之一，ID 固定为 A/B/C/D。
type Option struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Question 是题库中的一道题；Answer/Explain 只返回给房主。
type Question struct {
	ID       string   `json:"id"`
	Category string   `json:"category"`
	Prompt   string   `json:"prompt"`
	Options  []Option `json:"options"`
	Answer   string   `json:"answer"`
	Explain  string   `json:"explain"`
}

// Category 是分类列表项。
type Category struct {
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Source string `json:"source,omitempty"`
}

// Request 是一次出题请求。
type Request struct {
	Category   string   `json:"category"`
	Count      int      `json:"count"`
	ExcludeIDs []string `json:"excludeIds"`
	Room       string   `json:"room"`
}

// Provider 抽象题库来源，后续 AI 出题只替换实现。
type Provider interface {
	Categories(ctx context.Context) []Category
	Questions(ctx context.Context, req Request) ([]Question, int, error)
}

// CategoryError 表示分类不存在，并带上可用分类供前端提示。
type CategoryError struct {
	Category   string
	Categories []string
}

func (e *CategoryError) Error() string {
	return "quiz: category not found: " + e.Category
}

// UnavailableError 表示 AI 出题暂时不可用，且固定题库也没有可兜底的题目。
type UnavailableError struct {
	Err error
}

func (e *UnavailableError) Error() string {
	if e.Err == nil {
		return "quiz: ai provider unavailable"
	}
	return "quiz: ai provider unavailable: " + e.Err.Error()
}

func (e *UnavailableError) Unwrap() error { return e.Err }
