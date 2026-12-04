package quiz

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
)

//go:embed data/questions.json
var dataFS embed.FS

type bankFile struct {
	Questions []Question `json:"questions"`
}

// FixedProvider 从编译进二进制的 JSON 题库出题。
type FixedProvider struct {
	all        []Question
	byCategory map[string][]Question
	categories []Category
	order      []string
	aliases    map[string]string
}

// LoadFixed 加载并校验内置题库。
func LoadFixed() (*FixedProvider, error) {
	raw, err := dataFS.ReadFile("data/questions.json")
	if err != nil {
		return nil, fmt.Errorf("quiz: read bank: %w", err)
	}
	var file bankFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("quiz: parse bank: %w", err)
	}
	if err := ValidateQuestions(file.Questions); err != nil {
		return nil, err
	}

	p := &FixedProvider{
		all:        file.Questions,
		byCategory: make(map[string][]Question),
		aliases: map[string]string{
			"history":   "历史",
			"地理学":       "地理",
			"geography": "地理",
			"science":   "科学",
			"自然科学":      "科学",
			"film":      "影视",
			"movie":     "影视",
			"影视剧":       "影视",
			"sports":    "体育",
			"sport":     "体育",
			"life":      "生活常识",
			"常识":        "生活常识",
		},
	}
	seenCategory := make(map[string]bool)
	counts := make(map[string]int)
	for _, q := range file.Questions {
		key := normalizeCategory(q.Category)
		if key == "" {
			continue
		}
		if !seenCategory[key] {
			seenCategory[key] = true
			p.order = append(p.order, q.Category)
		}
		counts[key]++
		p.byCategory[key] = append(p.byCategory[key], q)
	}
	for _, name := range p.order {
		p.categories = append(p.categories, Category{Name: name, Count: counts[normalizeCategory(name)]})
	}
	return p, nil
}

// MustLoadFixed 供启动时使用；题库损坏属于构建/发布错误，直接 panic。
func MustLoadFixed() *FixedProvider {
	p, err := LoadFixed()
	if err != nil {
		panic(err)
	}
	return p
}

// Categories 返回题库分类；数据不可变，直接返回副本。
func (p *FixedProvider) Categories(context.Context) []Category {
	out := make([]Category, len(p.categories))
	copy(out, p.categories)
	return out
}

// Questions 按分类抽题，排除 excludeIds，返回可用题数与随机题目。
func (p *FixedProvider) Questions(ctx context.Context, req Request) ([]Question, int, error) {
	select {
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	default:
	}

	category, err := p.resolveCategory(req.Category)
	if err != nil {
		return nil, 0, err
	}
	key := normalizeCategory(category)
	pool := p.byCategory[key]

	excluded := make(map[string]struct{}, len(req.ExcludeIDs))
	for _, id := range req.ExcludeIDs {
		excluded[id] = struct{}{}
	}
	filtered := make([]Question, 0, len(pool))
	for _, q := range pool {
		if _, skip := excluded[q.ID]; skip {
			continue
		}
		filtered = append(filtered, q)
	}
	remaining := len(filtered)

	count := req.Count
	if count <= 0 {
		count = 8
	}
	if count > 20 {
		count = 20
	}
	rand.Shuffle(len(filtered), func(i, j int) {
		filtered[i], filtered[j] = filtered[j], filtered[i]
	})
	if count > len(filtered) {
		count = len(filtered)
	}
	out := make([]Question, 0, count)
	for _, q := range filtered[:count] {
		out = append(out, cloneQuestion(q))
	}
	return out, remaining, nil
}

func (p *FixedProvider) resolveCategory(input string) (string, error) {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return "", &CategoryError{Category: raw, Categories: p.categoryNames()}
	}
	key := normalizeCategory(raw)

	if name, ok := p.aliases[key]; ok {
		return name, nil
	}
	for _, name := range p.order {
		if normalizeCategory(name) == key {
			return name, nil
		}
	}

	// 允许房主输入“历史知识”“科学类”这类带修饰的分类。
	var candidates []string
	for _, name := range p.order {
		catKey := normalizeCategory(name)
		if catKey == "" {
			continue
		}
		if strings.Contains(key, catKey) || strings.Contains(catKey, key) {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	return "", &CategoryError{Category: raw, Categories: p.categoryNames()}
}

func (p *FixedProvider) categoryNames() []string {
	out := make([]string, 0, len(p.order))
	out = append(out, p.order...)
	sort.Strings(out)
	return out
}

// ValidateQuestions 校验题库结构与内容。
func ValidateQuestions(questions []Question) error {
	if len(questions) == 0 {
		return fmt.Errorf("quiz: empty question bank")
	}
	seen := make(map[string]struct{}, len(questions))
	for i, q := range questions {
		if strings.TrimSpace(q.ID) == "" {
			return fmt.Errorf("quiz: question %d has empty id", i)
		}
		if _, dup := seen[q.ID]; dup {
			return fmt.Errorf("quiz: duplicate question id %q", q.ID)
		}
		seen[q.ID] = struct{}{}
		if strings.TrimSpace(q.Category) == "" {
			return fmt.Errorf("quiz: question %q has empty category", q.ID)
		}
		if strings.TrimSpace(q.Prompt) == "" {
			return fmt.Errorf("quiz: question %q has empty prompt", q.ID)
		}
		if strings.TrimSpace(q.Explain) == "" {
			return fmt.Errorf("quiz: question %q has empty explain", q.ID)
		}
		if len(q.Options) != 4 {
			return fmt.Errorf("quiz: question %q has %d options, want 4", q.ID, len(q.Options))
		}
		optionIDs := make(map[string]struct{}, 4)
		for _, opt := range q.Options {
			if strings.TrimSpace(opt.ID) == "" || strings.TrimSpace(opt.Text) == "" {
				return fmt.Errorf("quiz: question %q has empty option", q.ID)
			}
			if _, dup := optionIDs[opt.ID]; dup {
				return fmt.Errorf("quiz: question %q duplicate option %q", q.ID, opt.ID)
			}
			optionIDs[opt.ID] = struct{}{}
		}
		for _, id := range []string{"A", "B", "C", "D"} {
			if _, ok := optionIDs[id]; !ok {
				return fmt.Errorf("quiz: question %q missing option %s", q.ID, id)
			}
		}
		if _, ok := optionIDs[q.Answer]; !ok {
			return fmt.Errorf("quiz: question %q answer %q not in options", q.ID, q.Answer)
		}
	}
	return nil
}

func cloneQuestion(q Question) Question {
	out := q
	out.Options = append([]Option(nil), q.Options...)
	return out
}

func normalizeCategory(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
