package quiz

import (
	"slices"
	"testing"

	"discord-daily-quiz-bot/internal/store"
)

func makePool() []store.Question {
	return []store.Question{
		{ID: "c1", Category: store.CategoryCommon, Prompt: "c1", Choices: []string{"a", "b", "c", "d"}, Enabled: true},
		{ID: "c2", Category: store.CategoryCommon, Prompt: "c2", Choices: []string{"a", "b", "c", "d"}, Enabled: true},
		{ID: "c3", Category: store.CategoryCommon, Prompt: "c3", Choices: []string{"a", "b", "c", "d"}, Enabled: true},
		{ID: "j1", Category: store.CategoryJapanese, Prompt: "j1", Choices: []string{"a", "b", "c", "d"}, Enabled: true},
		{ID: "m1", Category: store.CategoryMath, Prompt: "m1", Choices: []string{"a", "b", "c", "d"}, Enabled: true},
		{ID: "off", Category: store.CategoryCommon, Prompt: "off", Choices: []string{"a", "b", "c", "d"}, Enabled: false},
	}
}

func TestPickQuestionPriority(t *testing.T) {
	pool := makePool()

	// Priority 1: avoids askedToday and recentIDs
	for range 20 {
		q, order, err := PickQuestion(pool, store.CategoryCommon, []string{"c1"}, []string{"c2"}, "")
		if err != nil || q.ID != "c3" {
			t.Fatalf("expected c3, got %v err=%v", q, err)
		}
		if len(order) != 4 {
			t.Fatalf("bad order %v", order)
		}
		sorted := slices.Clone(order)
		slices.Sort(sorted)
		if !slices.Equal(sorted, []int{0, 1, 2, 3}) {
			t.Fatalf("order not permutation: %v", order)
		}
	}

	// Priority 2: recent exhausted, falls back to notToday
	q, _, err := PickQuestion(pool, store.CategoryCommon, []string{"c1"}, []string{"c2", "c3"}, "")
	if err != nil || (q.ID != "c2" && q.ID != "c3") {
		t.Fatalf("expected c2 or c3, got %v err=%v", q, err)
	}

	// Priority 3: today exhausted, avoids lastID
	for range 10 {
		q, _, err := PickQuestion(pool, store.CategoryCommon, []string{"c1", "c2", "c3"}, nil, "c2")
		if err != nil || q.ID == "c2" || q.ID == "off" {
			t.Fatalf("unexpected fallback %v err=%v", q, err)
		}
	}

	// Empty category
	if _, _, err := PickQuestion(nil, store.CategoryCommon, nil, nil, ""); err != ErrNoQuestions {
		t.Fatalf("want ErrNoQuestions, got %v", err)
	}
}

func TestNextCategoryBalancing(t *testing.T) {
	cfg := store.GuildConfig{DailyCommonQuota: 3, DailyAcademicQuota: 5}
	if got := NextCategory(store.Target{CommonCorrect: 2}, cfg); got != store.CategoryCommon {
		t.Fatalf("want common, got %s", got)
	}
	if got := NextCategory(store.Target{CommonCorrect: 3, JapaneseCorrect: 1, MathCorrect: 2}, cfg); got != store.CategoryJapanese {
		t.Fatalf("want japanese, got %s", got)
	}
	if got := NextCategory(store.Target{CommonCorrect: 3, JapaneseCorrect: 3, MathCorrect: 2}, cfg); got != store.CategoryMath {
		t.Fatalf("want math, got %s", got)
	}
}

func TestAppendRecent(t *testing.T) {
	var ids []string
	ids = AppendRecent(ids, "a", 3)
	ids = AppendRecent(ids, "b", 3)
	ids = AppendRecent(ids, "c", 3)
	ids = AppendRecent(ids, "a", 3) // deduplicate & move to end
	if !slices.Equal(ids, []string{"b", "c", "a"}) {
		t.Fatalf("got %v", ids)
	}
	ids = AppendRecent(ids, "d", 3)
	if !slices.Equal(ids, []string{"c", "a", "d"}) {
		t.Fatalf("got %v", ids)
	}
}

func TestIsCleared(t *testing.T) {
	cfg := store.GuildConfig{DailyCommonQuota: 3, DailyAcademicQuota: 5}
	if IsCleared(store.Target{CommonCorrect: 3, JapaneseCorrect: 2, MathCorrect: 2}, cfg) {
		t.Fatal("4 academic should not clear")
	}
	if !IsCleared(store.Target{CommonCorrect: 3, JapaneseCorrect: 3, MathCorrect: 2}, cfg) {
		t.Fatal("3+5 should clear")
	}
}
