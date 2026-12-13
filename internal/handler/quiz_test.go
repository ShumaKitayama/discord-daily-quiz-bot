package handler

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"discord-daily-quiz-bot/internal/discord"
	"discord-daily-quiz-bot/internal/store"
)

type mockStore struct {
	mu        sync.Mutex
	configs   map[string]store.GuildConfig
	targets   map[string]store.Target
	questions map[string]store.Question
	logs      map[string]store.DailyLog
}

func newMockStore() *mockStore {
	return &mockStore{
		configs:   map[string]store.GuildConfig{},
		targets:   map[string]store.Target{},
		questions: map[string]store.Question{},
		logs:      map[string]store.DailyLog{},
	}
}

func (m *mockStore) GetGuildConfig(_ context.Context, g string) (*store.GuildConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.configs[g]
	if !ok {
		return nil, store.ErrNotFound
	}
	return &c, nil
}
func (m *mockStore) SetGuildConfig(_ context.Context, c store.GuildConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.configs[c.GuildID] = c
	return nil
}
func (m *mockStore) ListGuildConfigs(_ context.Context) ([]store.GuildConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.GuildConfig
	for _, c := range m.configs {
		out = append(out, c)
	}
	return out, nil
}
func (m *mockStore) TryClaimDailyReset(_ context.Context, g, cycle string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.configs[g]
	if !ok || c.LastResetDate >= cycle {
		return false, nil
	}
	c.LastResetDate = cycle
	c.UpdatedAt = now
	m.configs[g] = c
	return true, nil
}
func (m *mockStore) GetTarget(_ context.Context, g, u string) (*store.Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.targets[g+"_"+u]
	if !ok {
		return nil, store.ErrNotFound
	}
	return &t, nil
}
func (m *mockStore) SetTarget(_ context.Context, t store.Target) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.targets[t.GuildID+"_"+t.UserID] = t
	return nil
}
func (m *mockStore) ListActiveTargets(_ context.Context, g string) ([]store.Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.Target
	for _, t := range m.targets {
		if t.GuildID == g && t.Active {
			out = append(out, t)
		}
	}
	return out, nil
}
func (m *mockStore) ListEnabledQuestions(_ context.Context) ([]store.Question, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.Question
	for _, q := range m.questions {
		if q.Enabled {
			out = append(out, q)
		}
	}
	return out, nil
}
func (m *mockStore) UpsertQuestion(_ context.Context, q store.Question) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.questions[q.ID] = q
	return nil
}
func (m *mockStore) DisableQuestion(_ context.Context, id string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.questions[id]
	if !ok {
		return store.ErrNotFound
	}
	q.Enabled = false
	q.UpdatedAt = now
	m.questions[id] = q
	return nil
}
func (m *mockStore) SaveDailyLog(_ context.Context, l store.DailyLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs[l.GuildID+"_"+l.UserID+"_"+l.CycleDate] = l
	return nil
}

type mockDiscord struct {
	mu      sync.Mutex
	members map[string][]string
	sent    []discord.CreateMessageRequest
}

func newMockDiscord() *mockDiscord {
	return &mockDiscord{members: map[string][]string{}}
}

func (d *mockDiscord) GetGuildMember(_ context.Context, g, u string) (*discord.GuildMember, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	roles, ok := d.members[g+"_"+u]
	if !ok {
		return nil, &discord.APIError{StatusCode: 404}
	}
	return &discord.GuildMember{Roles: slices.Clone(roles)}, nil
}
func (d *mockDiscord) AddMemberRole(_ context.Context, g, u, r string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := g + "_" + u
	if !slices.Contains(d.members[key], r) {
		d.members[key] = append(d.members[key], r)
	}
	return nil
}
func (d *mockDiscord) RemoveMemberRole(_ context.Context, g, u, r string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := g + "_" + u
	var next []string
	for _, x := range d.members[key] {
		if x != r {
			next = append(next, x)
		}
	}
	d.members[key] = next
	return nil
}
func (d *mockDiscord) SendMessage(_ context.Context, _ string, req discord.CreateMessageRequest) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sent = append(d.sent, req)
	return nil
}

func seedQuestions(ms *mockStore) {
	for i := 1; i <= 5; i++ {
		_ = ms.UpsertQuestion(context.Background(), store.Question{
			ID: fmt.Sprintf("cm_%02d", i), Category: store.CategoryCommon, Prompt: "c",
			Choices: []string{"correct", "w1", "w2", "w3"}, CorrectIndex: 0, Explanation: "exp", Enabled: true,
		})
		_ = ms.UpsertQuestion(context.Background(), store.Question{
			ID: fmt.Sprintf("jp_%02d", i), Category: store.CategoryJapanese, Prompt: "j",
			Choices: []string{"correct", "w1", "w2", "w3"}, CorrectIndex: 0, Explanation: "exp", Enabled: true,
		})
		_ = ms.UpsertQuestion(context.Background(), store.Question{
			ID: fmt.Sprintf("ma_%02d", i), Category: store.CategoryMath, Prompt: "m",
			Choices: []string{"correct", "w1", "w2", "w3"}, CorrectIndex: 0, Explanation: "exp", Enabled: true,
		})
	}
}

func setupQuizEnv() (*Handler, *mockStore, *mockDiscord, time.Time) {
	ms, md := newMockStore(), newMockDiscord()
	seedQuestions(ms)
	now := time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC) // 13:00 JST
	h := New(ms, md, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.Now = func() time.Time { return now }
	_ = ms.SetGuildConfig(context.Background(), store.GuildConfig{
		GuildID: "g1", TargetRoleID: "R_TARGET", UnverifiedRoleID: "R_UNVERIFIED",
		AuthChannelID: "C_AUTH", DailyCommonQuota: 3, DailyAcademicQuota: 5,
		WrongCooldownSec: 15, LastResetDate: "2026-12-13",
	})
	_ = ms.SetTarget(context.Background(), store.Target{
		GuildID: "g1", UserID: "u1", Active: true, CurrentDate: "2026-12-13",
	})
	md.members["g1_u1"] = []string{"R_TARGET", "R_UNVERIFIED"}
	return h, ms, md, now
}

func btnInteraction(user, customID string) *discord.Interaction {
	return &discord.Interaction{
		Type: discord.InteractionTypeMessageComponent, GuildID: "g1", ChannelID: "C_AUTH",
		Member: &discord.Member{User: &discord.User{ID: user}},
		Data:   &discord.InteractionData{CustomID: customID, ComponentType: discord.ComponentTypeButton},
	}
}

func findSlotForCorrect(t *store.Target) int {
	for s, idx := range t.CurrentChoiceOrder {
		if idx == 0 {
			return s
		}
	}
	return 0
}

func TestFullPassFlow8Questions(t *testing.T) {
	h, ms, md, _ := setupQuizEnv()
	resp := h.handleComponent(context.Background(), btnInteraction("u1", customIDStart))
	if resp.Data.Flags != discord.MessageFlagEphemeral {
		t.Fatal("must be ephemeral")
	}

	for step := range 8 {
		tgt, _ := ms.GetTarget(context.Background(), "g1", "u1")
		slot := findSlotForCorrect(tgt)
		cid := fmt.Sprintf("quiz:ans:2026-12-13:%s:%d", tgt.CurrentQuestionID, slot)
		ansResp := h.handleComponent(context.Background(), btnInteraction("u1", cid))
		if step < 7 {
			if !strings.Contains(ansResp.Data.Embeds[0].Title, "正解") {
				t.Fatalf("step %d: %s", step, ansResp.Data.Embeds[0].Title)
			}
			nextResp := h.handleComponent(context.Background(), btnInteraction("u1", "quiz:next:2026-12-13"))
			if len(nextResp.Data.Components) == 0 {
				t.Fatalf("step %d: missing answer buttons", step)
			}
		} else {
			if !strings.Contains(ansResp.Data.Embeds[0].Title, "合格") {
				t.Fatalf("final step: %s", ansResp.Data.Embeds[0].Title)
			}
		}
	}

	tgt, _ := ms.GetTarget(context.Background(), "g1", "u1")
	if !tgt.Cleared || tgt.CommonCorrect != 3 || tgt.AcademicCorrect() != 5 {
		t.Fatalf("target not cleared: %+v", tgt)
	}
	if slices.Contains(md.members["g1_u1"], "R_UNVERIFIED") {
		t.Fatal("unverified role must be removed on pass")
	}
	if !slices.Contains(md.members["g1_u1"], "R_TARGET") {
		t.Fatal("target role must stay")
	}
	if len(ms.logs) != 1 {
		t.Fatalf("daily log missing")
	}
}

func TestWrongAnswerCooldownAnd15MinResume(t *testing.T) {
	h, ms, _, now := setupQuizEnv()
	h.handleComponent(context.Background(), btnInteraction("u1", customIDStart))
	tgt, _ := ms.GetTarget(context.Background(), "g1", "u1")
	firstQ := tgt.CurrentQuestionID

	// Pick wrong slot
	wrongSlot := (findSlotForCorrect(tgt) + 1) % 4
	ansResp := h.handleComponent(context.Background(), btnInteraction("u1", fmt.Sprintf("quiz:ans:2026-12-13:%s:%d", firstQ, wrongSlot)))
	if !strings.Contains(ansResp.Data.Embeds[0].Title, "不正解") {
		t.Fatalf("expected wrong: %s", ansResp.Data.Embeds[0].Title)
	}

	// Next immediately -> cooldown
	cdResp := h.handleComponent(context.Background(), btnInteraction("u1", "quiz:next:2026-12-13"))
	if !strings.Contains(cdResp.Data.Embeds[0].Title, "クールダウン") {
		t.Fatalf("expected cooldown: %s", cdResp.Data.Embeds[0].Title)
	}

	// Advance 16 seconds -> new question (not firstQ)
	later := now.Add(16 * time.Second)
	h.Now = func() time.Time { return later }
	nextResp := h.handleComponent(context.Background(), btnInteraction("u1", "quiz:next:2026-12-13"))
	tgt, _ = ms.GetTarget(context.Background(), "g1", "u1")
	if tgt.CurrentQuestionID == "" || tgt.CurrentQuestionID == firstQ {
		t.Fatalf("expected different question, got %s", tgt.CurrentQuestionID)
	}
	if len(nextResp.Data.Components) == 0 {
		t.Fatal("missing buttons")
	}

	// Simulate 15-min token expiry: user clicks Start again -> resumes exact same CurrentQuestionID
	savedQ := tgt.CurrentQuestionID
	h.handleComponent(context.Background(), btnInteraction("u1", customIDStart))
	tgt, _ = ms.GetTarget(context.Background(), "g1", "u1")
	if tgt.CurrentQuestionID != savedQ {
		t.Fatalf("resume changed question from %s to %s", savedQ, tgt.CurrentQuestionID)
	}
}

func TestNoonRolloverMidQuiz(t *testing.T) {
	h, ms, _, _ := setupQuizEnv()
	h.handleComponent(context.Background(), btnInteraction("u1", customIDStart))
	tgt, _ := ms.GetTarget(context.Background(), "g1", "u1")
	qID := tgt.CurrentQuestionID

	// Cross JST 12:00 next day
	nextDay := time.Date(2026, 12, 14, 3, 1, 0, 0, time.UTC) // 12:01 JST
	h.Now = func() time.Time { return nextDay }
	resp := h.handleComponent(context.Background(), btnInteraction("u1", fmt.Sprintf("quiz:ans:2026-12-13:%s:0", qID)))
	if !strings.Contains(resp.Data.Embeds[0].Title, "日付が切り替わりました") {
		t.Fatalf("expected rollover notice, got %s", resp.Data.Embeds[0].Title)
	}
	tgt, _ = ms.GetTarget(context.Background(), "g1", "u1")
	if tgt.CurrentDate != "2026-12-14" || tgt.CommonCorrect != 0 {
		t.Fatalf("target not reset: %+v", tgt)
	}
}

func TestAdminCommands(t *testing.T) {
	h, ms, md, _ := setupQuizEnv()
	adminCmd := func(perms, sub string, opts ...discord.Option) string {
		in := &discord.Interaction{
			Type: discord.InteractionTypeApplicationCommand, GuildID: "g1", ChannelID: "C_AUTH",
			Member: &discord.Member{User: &discord.User{ID: "admin1"}, Permissions: perms},
			Data: &discord.InteractionData{Name: "quiz-admin", Options: []discord.Option{
				{Name: sub, Type: discord.OptionTypeSubCommand, Options: opts},
			}},
		}
		return h.handleCommand(context.Background(), in).Data.Content
	}

	if !strings.Contains(adminCmd("0", "panel"), "管理者") {
		t.Fatal("non-admin must be rejected")
	}
	if !strings.Contains(adminCmd("32", "panel"), "設置しました") || len(md.sent) != 1 {
		t.Fatal("panel should be sent")
	}
	if !strings.Contains(adminCmd("32", "target-add", discord.Option{Name: "user", Type: 6, Value: "u2"}), "追加") {
		t.Fatal("target-add failed")
	}
	if !slices.Contains(md.members["g1_u2"], "R_UNVERIFIED") {
		t.Fatal("u2 must receive unverified role")
	}
	if !strings.Contains(adminCmd("32", "force-unlock", discord.Option{Name: "user", Type: 6, Value: "u2"}), "強制解除") {
		t.Fatal("force-unlock failed")
	}
	if slices.Contains(md.members["g1_u2"], "R_UNVERIFIED") {
		t.Fatal("u2 unverified role should be removed")
	}
	if !strings.Contains(adminCmd("32", "force-lock", discord.Option{Name: "user", Type: 6, Value: "u2"}), "再認証状態") {
		t.Fatal("force-lock failed")
	}
	if !slices.Contains(md.members["g1_u2"], "R_UNVERIFIED") {
		t.Fatal("u2 unverified role should be re-added")
	}
	_ = ms
}
