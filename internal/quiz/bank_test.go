package quiz

import (
	"context"
	"errors"
	"testing"
)

func TestFixedBank(t *testing.T) {
	p, err := LoadFixed()
	if err != nil {
		t.Fatalf("LoadFixed: %v", err)
	}
	cats := p.Categories(context.Background())
	if len(cats) != 6 {
		t.Fatalf("categories = %d, want 6", len(cats))
	}
	total := 0
	for _, c := range cats {
		if c.Count != 10 {
			t.Errorf("category %q count = %d, want 10", c.Name, c.Count)
		}
		total += c.Count
	}
	if total != 60 {
		t.Fatalf("total questions = %d, want 60", total)
	}
}

func TestQuestionsFilterAndExclude(t *testing.T) {
	p := MustLoadFixed()
	ctx := context.Background()

	qs, remaining, err := p.Questions(ctx, Request{Category: "历史", Count: 5})
	if err != nil {
		t.Fatalf("Questions: %v", err)
	}
	if len(qs) != 5 || remaining != 10 {
		t.Fatalf("got %d questions, remaining %d; want 5, 10", len(qs), remaining)
	}
	seen := map[string]bool{}
	for _, q := range qs {
		if seen[q.ID] {
			t.Fatalf("duplicate question %q", q.ID)
		}
		seen[q.ID] = true
		if q.Category != "历史" || len(q.Options) != 4 {
			t.Fatalf("bad question: %+v", q)
		}
	}

	exclude := []string{qs[0].ID, qs[1].ID}
	qs2, remaining2, err := p.Questions(ctx, Request{Category: "历史", Count: 10, ExcludeIDs: exclude})
	if err != nil {
		t.Fatalf("Questions exclude: %v", err)
	}
	if len(qs2) != 8 || remaining2 != 8 {
		t.Fatalf("exclude got %d questions, remaining %d; want 8, 8", len(qs2), remaining2)
	}
	for _, q := range qs2 {
		if q.ID == exclude[0] || q.ID == exclude[1] {
			t.Fatalf("excluded question returned: %s", q.ID)
		}
	}
}

func TestQuestionsCategoryResolution(t *testing.T) {
	p := MustLoadFixed()
	ctx := context.Background()

	for _, input := range []string{"历史", " 历史 ", "历史知识", "history"} {
		qs, _, err := p.Questions(ctx, Request{Category: input, Count: 1})
		if err != nil {
			t.Fatalf("category %q: %v", input, err)
		}
		if len(qs) != 1 || qs[0].Category != "历史" {
			t.Fatalf("category %q resolved to %+v", input, qs)
		}
	}

	_, _, err := p.Questions(ctx, Request{Category: "不存在的分类", Count: 1})
	var categoryErr *CategoryError
	if !errors.As(err, &categoryErr) {
		t.Fatalf("want CategoryError, got %v", err)
	}
	if len(categoryErr.Categories) != 6 {
		t.Fatalf("suggestions = %v, want 6", categoryErr.Categories)
	}

	if _, _, err := p.Questions(ctx, Request{Category: "", Count: 1}); err == nil {
		t.Fatal("empty category should fail")
	}
}

func TestQuestionCountBounds(t *testing.T) {
	p := MustLoadFixed()
	ctx := context.Background()

	qs, _, err := p.Questions(ctx, Request{Category: "科学"})
	if err != nil {
		t.Fatalf("default count: %v", err)
	}
	if len(qs) != 8 {
		t.Fatalf("default count = %d, want 8", len(qs))
	}

	qs, _, err = p.Questions(ctx, Request{Category: "科学", Count: 99})
	if err != nil {
		t.Fatalf("max count: %v", err)
	}
	if len(qs) != 10 {
		t.Fatalf("max count returned %d, want bank size 10", len(qs))
	}

	qs, remaining, err := p.Questions(ctx, Request{Category: "科学", Count: 1, ExcludeIDs: allIDs(p)})
	if err != nil {
		t.Fatalf("all excluded: %v", err)
	}
	if len(qs) != 0 || remaining != 0 {
		t.Fatalf("all excluded got %d, remaining %d", len(qs), remaining)
	}
}

func allIDs(p *FixedProvider) []string {
	out := make([]string, 0, len(p.all))
	for _, q := range p.all {
		out = append(out, q.ID)
	}
	return out
}
