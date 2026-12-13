package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestCronTickDailyResetAndReentryAudit(t *testing.T) {
	h, ms, md, _ := setupQuizEnv()
	// u1 cleared yesterday (2026-12-12) and lost all roles (simulating leave + rejoin)
	c := ms.configs["g1"]
	c.LastResetDate = "2026-12-12"
	ms.configs["g1"] = c

	tgt := ms.targets["g1_u1"]
	tgt.CurrentDate = "2026-12-12"
	tgt.Cleared = true
	tgt.CommonCorrect = 3
	ms.targets["g1_u1"] = tgt
	md.members["g1_u1"] = []string{} // rejoined with zero roles

	rec := httptest.NewRecorder()
	h.HandleCronTick(rec, httptest.NewRequest(http.MethodPost, "/cron/tick", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	var sum cronSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &sum)
	if sum.Resets != 1 || sum.RolesRestored != 2 {
		t.Fatalf("summary %+v", sum)
	}
	if !slices.Contains(md.members["g1_u1"], "R_TARGET") || !slices.Contains(md.members["g1_u1"], "R_UNVERIFIED") {
		t.Fatalf("roles not restored: %v", md.members["g1_u1"])
	}
	if ms.targets["g1_u1"].Cleared || ms.targets["g1_u1"].CurrentDate != "2026-12-13" {
		t.Fatalf("target not reset: %+v", ms.targets["g1_u1"])
	}
}

func TestCronTickConcurrentIdempotent(t *testing.T) {
	h, ms, _, _ := setupQuizEnv()
	c := ms.configs["g1"]
	c.LastResetDate = "2026-12-12"
	ms.configs["g1"] = c

	var wg sync.WaitGroup
	totalResets := 0
	var mu sync.Mutex
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.HandleCronTick(rec, httptest.NewRequest(http.MethodPost, "/cron/tick", nil))
			var sum cronSummary
			_ = json.Unmarshal(rec.Body.Bytes(), &sum)
			mu.Lock()
			totalResets += sum.Resets
			mu.Unlock()
		}()
	}
	wg.Wait()
	if totalResets != 1 {
		t.Fatalf("daily reset must be claimed once, got %d", totalResets)
	}
	_ = time.Second
}
