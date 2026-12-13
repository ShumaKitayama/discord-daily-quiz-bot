package quiz

import (
	"crypto/rand"
	"errors"
	"math/big"
	"slices"

	"discord-daily-quiz-bot/internal/store"
)

// Recent-question history window sizes to minimize repeats within a month.
const (
	RecentCommonLimit   = 90
	RecentAcademicLimit = 150
)

// ErrNoQuestions is returned when no enabled questions exist for the requested category.
var ErrNoQuestions = errors.New("no questions available")

// IsCleared reports whether the target has met both common and academic quotas.
func IsCleared(t store.Target, cfg store.GuildConfig) bool {
	cq := cfg.DailyCommonQuota
	if cq <= 0 {
		cq = store.DefaultCommonQuota
	}
	aq := cfg.DailyAcademicQuota
	if aq <= 0 {
		aq = store.DefaultAcademicQuota
	}
	return t.CommonCorrect >= cq && t.AcademicCorrect() >= aq
}

// NextCategory selects the next category: common first, then balanced japanese/math.
func NextCategory(t store.Target, cfg store.GuildConfig) string {
	cq := cfg.DailyCommonQuota
	if cq <= 0 {
		cq = store.DefaultCommonQuota
	}
	if t.CommonCorrect < cq {
		return store.CategoryCommon
	}
	if t.JapaneseCorrect < t.MathCorrect {
		return store.CategoryJapanese
	}
	if t.MathCorrect < t.JapaneseCorrect {
		return store.CategoryMath
	}
	if randInt(2) == 0 {
		return store.CategoryJapanese
	}
	return store.CategoryMath
}

// PickQuestion chooses a random question in category avoiding askedToday and recentIDs.
// It falls back gracefully if pools are exhausted, and returns a shuffled [0..3] choice order.
func PickQuestion(pool []store.Question, category string, askedToday, recentIDs []string, lastID string) (*store.Question, []int, error) {
	var catPool []store.Question
	for _, q := range pool {
		if q.Enabled && q.Category == category && len(q.Choices) == 4 {
			catPool = append(catPool, q)
		}
	}
	if len(catPool) == 0 {
		return nil, nil, ErrNoQuestions
	}

	var fresh, notToday, notLast []store.Question
	for _, q := range catPool {
		inToday := slices.Contains(askedToday, q.ID)
		inRecent := slices.Contains(recentIDs, q.ID)
		if !inToday && !inRecent {
			fresh = append(fresh, q)
		}
		if !inToday {
			notToday = append(notToday, q)
		}
		if q.ID != lastID {
			notLast = append(notLast, q)
		}
	}

	candidates := fresh
	if len(candidates) == 0 {
		candidates = notToday
	}
	if len(candidates) == 0 {
		candidates = notLast
	}
	if len(candidates) == 0 {
		candidates = catPool
	}

	picked := candidates[randInt(len(candidates))]
	order := shuffle4()
	return &picked, order, nil
}

// AppendRecent appends id to a FIFO history capped at limit (deduplicating if already present).
func AppendRecent(ids []string, id string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	out := make([]string, 0, len(ids)+1)
	for _, existing := range ids {
		if existing != id {
			out = append(out, existing)
		}
	}
	out = append(out, id)
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func shuffle4() []int {
	order := []int{0, 1, 2, 3}
	for i := 3; i > 0; i-- {
		j := randInt(i + 1)
		order[i], order[j] = order[j], order[i]
	}
	return order
}

func randInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}
