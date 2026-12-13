package main

import (
	"path/filepath"
	"testing"

	"discord-daily-quiz-bot/internal/store"
)

func TestQuestionBankValidAnd320Questions(t *testing.T) {
	qs, err := loadAndValidate(filepath.Join("..", "..", "questions"))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, q := range qs {
		if q.Enabled {
			counts[q.Category]++
		}
	}
	if counts[store.CategoryCommon] != 120 || counts[store.CategoryJapanese] != 100 || counts[store.CategoryMath] != 100 {
		t.Fatalf("unexpected counts: %v (total=%d)", counts, len(qs))
	}
}
