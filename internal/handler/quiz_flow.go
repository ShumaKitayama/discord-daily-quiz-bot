package handler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"discord-daily-quiz-bot/internal/discord"
	"discord-daily-quiz-bot/internal/quiz"
	"discord-daily-quiz-bot/internal/store"
	"discord-daily-quiz-bot/internal/util"
)

const (
	customIDStart = "quiz:start"

	colorInfo    = 0x3498DB
	colorSuccess = 0x2ECC71
	colorError   = 0xE74C3C
)

var choiceLetters = [4]string{"A", "B", "C", "D"}

func categoryLabel(cat string) string {
	switch cat {
	case store.CategoryCommon:
		return "常識問題"
	case store.CategoryJapanese:
		return "国語"
	case store.CategoryMath:
		return "算数・数学"
	default:
		return cat
	}
}

func quotas(cfg store.GuildConfig) (common, academic, cooldown int) {
	common = cfg.DailyCommonQuota
	if common <= 0 {
		common = store.DefaultCommonQuota
	}
	academic = cfg.DailyAcademicQuota
	if academic <= 0 {
		academic = store.DefaultAcademicQuota
	}
	cooldown = cfg.WrongCooldownSec
	if cooldown < 0 {
		cooldown = 0
	}
	return common, academic, cooldown
}

func resetTargetForCycle(t *store.Target, cycleDate string, now time.Time) {
	t.CurrentDate = cycleDate
	t.Cleared = false
	t.ClearedAt = nil
	t.CommonCorrect = 0
	t.JapaneseCorrect = 0
	t.MathCorrect = 0
	t.TotalAttempts = 0
	t.AskedQuestionIDs = nil
	t.CurrentQuestionID = ""
	t.CurrentChoiceOrder = nil
	t.CooldownUntil = nil
	t.UpdatedAt = now
}

func (h *Handler) loadQuizContext(ctx context.Context, guildID, userID string) (*store.GuildConfig, *store.Target, string) {
	cfg, err := h.Store.GetGuildConfig(ctx, guildID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, "Botの初期設定がまだ完了していません。管理者に `/quiz-admin setup` の実行を依頼してください。"
	}
	if err != nil {
		h.Logger.Error("get guild config", "error", err)
		return nil, nil, internalErrMsg
	}

	target, err := h.Store.GetTarget(ctx, guildID, userID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !target.Active) {
		return nil, nil, "あなたはテストの対象者ではありません。通常通りサーバーを利用できます。"
	}
	if err != nil {
		h.Logger.Error("get target", "error", err)
		return nil, nil, internalErrMsg
	}
	return cfg, target, ""
}

func (h *Handler) handleStart(ctx context.Context, in *discord.Interaction) discord.InteractionResponse {
	cfg, target, msg := h.loadQuizContext(ctx, in.GuildID, in.UserID())
	if msg != "" {
		return ephemeralText(msg)
	}

	now := h.now()
	cycle := util.CycleDate(now)
	if target.CurrentDate != cycle {
		resetTargetForCycle(target, cycle, now)
	}

	if target.Cleared {
		// Self-heal: remove unverified role if still present.
		if cfg.UnverifiedRoleID != "" {
			if err := h.Discord.RemoveMemberRole(ctx, in.GuildID, in.UserID(), cfg.UnverifiedRoleID); err != nil && !discord.IsNotFound(err) {
				h.Logger.Warn("self-heal remove role", "error", err)
			}
		}
		return ephemeralEmbed(discord.CallbackTypeChannelMessageWithSource, discord.Embed{
			Title:       "本日のテストはクリア済みです",
			Description: "すでに合格条件を満たしています。次のリセット（日本時間 12:00）まで制限はありません。",
			Color:       colorSuccess,
		}, nil)
	}

	if rem := cooldownRemaining(target, now); rem > 0 {
		return ephemeralEmbed(discord.CallbackTypeChannelMessageWithSource, discord.Embed{
			Title:       "クールダウン中",
			Description: fmt.Sprintf("不正解後の待機時間中です。あと **%d秒** 待ってから下のボタンを押してください。", rem),
			Color:       colorError,
		}, nextButtonRow(cycle))
	}

	return h.presentQuestion(ctx, discord.CallbackTypeChannelMessageWithSource, cfg, target, cycle, now)
}

func (h *Handler) handleNext(ctx context.Context, in *discord.Interaction) discord.InteractionResponse {
	parts := strings.Split(in.Data.CustomID, ":")
	if len(parts) != 3 {
		return ephemeralText("不正な操作です。")
	}
	btnCycle := parts[2]

	cfg, target, msg := h.loadQuizContext(ctx, in.GuildID, in.UserID())
	if msg != "" {
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{Title: "エラー", Description: msg, Color: colorError}, nil)
	}

	now := h.now()
	cycle := util.CycleDate(now)
	if btnCycle != cycle || target.CurrentDate != cycle {
		resetTargetForCycle(target, cycle, now)
		if err := h.Store.SetTarget(ctx, *target); err != nil {
			h.Logger.Error("set target rollover", "error", err)
			return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{Title: "エラー", Description: internalErrMsg, Color: colorError}, nil)
		}
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "日付が切り替わりました（JST 12:00 リセット）",
			Description: "新しい日のテストにリセットされました。下のボタンから新しい問題を開始してください。",
			Color:       colorInfo,
		}, nextButtonRow(cycle))
	}

	if target.Cleared {
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "本日のテストはクリア済みです",
			Description: "制限はすでに解除されています。",
			Color:       colorSuccess,
		}, nil)
	}

	if rem := cooldownRemaining(target, now); rem > 0 {
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "クールダウン中",
			Description: fmt.Sprintf("あと **%d秒** 待ってから「次の問題へ」を押してください。", rem),
			Color:       colorError,
		}, nextButtonRow(cycle))
	}

	return h.presentQuestion(ctx, discord.CallbackTypeUpdateMessage, cfg, target, cycle, now)
}

func (h *Handler) handleAnswer(ctx context.Context, in *discord.Interaction) discord.InteractionResponse {
	// custom_id: quiz:ans:<cycle>:<questionID>:<slot 0..3>
	parts := strings.Split(in.Data.CustomID, ":")
	if len(parts) != 5 {
		return ephemeralText("不正な回答データです。")
	}
	btnCycle, qID := parts[2], parts[3]
	slot, err := strconv.Atoi(parts[4])
	if err != nil || slot < 0 || slot > 3 {
		return ephemeralText("不正な選択肢です。")
	}

	cfg, target, msg := h.loadQuizContext(ctx, in.GuildID, in.UserID())
	if msg != "" {
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{Title: "エラー", Description: msg, Color: colorError}, nil)
	}

	now := h.now()
	cycle := util.CycleDate(now)
	if btnCycle != cycle || target.CurrentDate != cycle {
		resetTargetForCycle(target, cycle, now)
		_ = h.Store.SetTarget(ctx, *target)
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "日付が切り替わりました（JST 12:00 リセット）",
			Description: "回答中にリセット時刻（12:00）を跨いだため、本日のテストへリセットされました。下のボタンから開始してください。",
			Color:       colorInfo,
		}, nextButtonRow(cycle))
	}

	if target.Cleared {
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "本日のテストはクリア済みです",
			Description: "制限はすでに解除されています。",
			Color:       colorSuccess,
		}, nil)
	}

	if target.CurrentQuestionID != qID || len(target.CurrentChoiceOrder) != 4 {
		// Stale button (e.g. double click); re-render current state cleanly.
		return h.presentQuestion(ctx, discord.CallbackTypeUpdateMessage, cfg, target, cycle, now)
	}

	pool, err := h.Store.ListEnabledQuestions(ctx)
	if err != nil {
		h.Logger.Error("list questions", "error", err)
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{Title: "エラー", Description: internalErrMsg, Color: colorError}, nil)
	}
	var q *store.Question
	for i := range pool {
		if pool[i].ID == qID {
			q = &pool[i]
			break
		}
	}
	if q == nil {
		target.CurrentQuestionID = ""
		target.CurrentChoiceOrder = nil
		_ = h.Store.SetTarget(ctx, *target)
		return h.presentQuestion(ctx, discord.CallbackTypeUpdateMessage, cfg, target, cycle, now)
	}

	chosenIdx := target.CurrentChoiceOrder[slot]
	correct := chosenIdx == q.CorrectIndex

	// Find which display letter (A..D) was the correct answer.
	correctLetter := "?"
	for s, idx := range target.CurrentChoiceOrder {
		if idx == q.CorrectIndex {
			correctLetter = choiceLetters[s]
			break
		}
	}

	target.TotalAttempts++
	target.AskedQuestionIDs = append(target.AskedQuestionIDs, q.ID)
	if q.Category == store.CategoryCommon {
		target.RecentCommonIDs = quiz.AppendRecent(target.RecentCommonIDs, q.ID, quiz.RecentCommonLimit)
	} else {
		target.RecentAcademicIDs = quiz.AppendRecent(target.RecentAcademicIDs, q.ID, quiz.RecentAcademicLimit)
	}
	target.CurrentQuestionID = ""
	target.CurrentChoiceOrder = nil
	target.UpdatedAt = now

	if correct {
		switch q.Category {
		case store.CategoryCommon:
			target.CommonCorrect++
		case store.CategoryJapanese:
			target.JapaneseCorrect++
		case store.CategoryMath:
			target.MathCorrect++
		}
	} else {
		_, _, cd := quotas(*cfg)
		if cd > 0 {
			until := now.Add(time.Duration(cd) * time.Second)
			target.CooldownUntil = &until
		}
	}

	cq, aq, cdSec := quotas(*cfg)
	if quiz.IsCleared(*target, *cfg) {
		target.Cleared = true
		target.ClearedAt = &now
		target.CooldownUntil = nil
		if err := h.Store.SetTarget(ctx, *target); err != nil {
			h.Logger.Error("save cleared target", "error", err)
			return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{Title: "エラー", Description: internalErrMsg, Color: colorError}, nil)
		}
		_ = h.Store.SaveDailyLog(ctx, store.DailyLog{
			GuildID:       in.GuildID,
			UserID:        in.UserID(),
			CycleDate:     cycle,
			ClearedAt:     now,
			TotalAttempts: target.TotalAttempts,
			TotalCorrect:  target.CommonCorrect + target.AcademicCorrect(),
		})
		roleWarn := ""
		if cfg.UnverifiedRoleID != "" {
			if err := h.Discord.RemoveMemberRole(ctx, in.GuildID, in.UserID(), cfg.UnverifiedRoleID); err != nil {
				h.Logger.Error("remove unverified role on pass", "error", err, "user_id", in.UserID())
				roleWarn = "\n\n⚠️ ロール解除の通信で一時エラーが発生しました（最大1分以内に自動解除されます）。"
			}
		}
		desc := fmt.Sprintf("✅ 正解！\n\n**解説**: %s\n\n🎉 **本日の合格条件（常識 %d/%d・国数 %d/%d）を達成しました！**\n制限ロールを解除しました。次のリセット（JST 12:00）まで通常通りサーバーを利用できます。%s",
			q.Explanation, target.CommonCorrect, cq, target.AcademicCorrect(), aq, roleWarn)
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "テスト合格！",
			Description: desc,
			Color:       colorSuccess,
		}, nil)
	}

	if err := h.Store.SetTarget(ctx, *target); err != nil {
		h.Logger.Error("save target after answer", "error", err)
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{Title: "エラー", Description: internalErrMsg, Color: colorError}, nil)
	}

	progress := fmt.Sprintf("現在の進捗: 常識 **%d/%d** | 国語・数学 **%d/%d**", target.CommonCorrect, cq, target.AcademicCorrect(), aq)
	if correct {
		return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
			Title:       "✅ 正解！",
			Description: fmt.Sprintf("**解説**: %s\n\n%s", q.Explanation, progress),
			Color:       colorSuccess,
		}, nextButtonRow(cycle))
	}

	cdNote := ""
	if cdSec > 0 {
		cdNote = fmt.Sprintf("\n⏳ **%d秒** 後に「次の問題へ」を押してください（別の問題に切り替わります）。", cdSec)
	}
	return ephemeralEmbed(discord.CallbackTypeUpdateMessage, discord.Embed{
		Title:       fmt.Sprintf("❌ 不正解（正解: %s）", correctLetter),
		Description: fmt.Sprintf("**正解**: %s. %s\n**解説**: %s\n\n%s%s", correctLetter, q.Choices[q.CorrectIndex], q.Explanation, progress, cdNote),
		Color:       colorError,
	}, nextButtonRow(cycle))
}

func (h *Handler) presentQuestion(ctx context.Context, cbType int, cfg *store.GuildConfig, target *store.Target, cycle string, now time.Time) discord.InteractionResponse {
	pool, err := h.Store.ListEnabledQuestions(ctx)
	if err != nil {
		h.Logger.Error("list questions", "error", err)
		return ephemeralEmbed(cbType, discord.Embed{Title: "エラー", Description: internalErrMsg, Color: colorError}, nil)
	}

	var q *store.Question
	var order []int

	// Resume existing unassigned-answer question if present (e.g. after 15-min Ephemeral expiry).
	if target.CurrentQuestionID != "" && len(target.CurrentChoiceOrder) == 4 {
		for i := range pool {
			if pool[i].ID == target.CurrentQuestionID {
				q = &pool[i]
				order = target.CurrentChoiceOrder
				break
			}
		}
	}

	if q == nil {
		cat := quiz.NextCategory(*target, *cfg)
		recent := target.RecentAcademicIDs
		if cat == store.CategoryCommon {
			recent = target.RecentCommonIDs
		}
		lastID := ""
		if len(target.AskedQuestionIDs) > 0 {
			lastID = target.AskedQuestionIDs[len(target.AskedQuestionIDs)-1]
		}
		q, order, err = quiz.PickQuestion(pool, cat, target.AskedQuestionIDs, recent, lastID)
		if err != nil {
			h.Logger.Error("pick question", "error", err, "category", cat)
			return ephemeralEmbed(cbType, discord.Embed{Title: "出題エラー", Description: "問題バンクに有効な問題が登録されていません。管理者に連絡してください。", Color: colorError}, nil)
		}
		target.CurrentQuestionID = q.ID
		target.CurrentChoiceOrder = order
		target.UpdatedAt = now
		if err := h.Store.SetTarget(ctx, *target); err != nil {
			h.Logger.Error("save picked question", "error", err)
			return ephemeralEmbed(cbType, discord.Embed{Title: "エラー", Description: internalErrMsg, Color: colorError}, nil)
		}
	}

	cq, aq, _ := quotas(*cfg)
	var sb strings.Builder
	fmt.Fprintf(&sb, "進捗: 常識 **%d/%d** | 国語・数学 **%d/%d**\n\n", target.CommonCorrect, cq, target.AcademicCorrect(), aq)
	fmt.Fprintf(&sb, "**Q.** %s\n\n", q.Prompt)
	buttons := make([]discord.Component, 4)
	for slot, idx := range order {
		fmt.Fprintf(&sb, "**%s.** %s\n", choiceLetters[slot], q.Choices[idx])
		buttons[slot] = discord.Component{
			Type:     discord.ComponentTypeButton,
			Style:    discord.ButtonStylePrimary,
			Label:    choiceLetters[slot],
			CustomID: fmt.Sprintf("quiz:ans:%s:%s:%d", cycle, q.ID, slot),
		}
	}

	return ephemeralEmbed(cbType, discord.Embed{
		Title:       fmt.Sprintf("【%s】", categoryLabel(q.Category)),
		Description: sb.String(),
		Color:       colorInfo,
		Footer:      &discord.Footer{Text: fmt.Sprintf("サイクル: %s | ID: %s", cycle, q.ID)},
	}, []discord.Component{{Type: discord.ComponentTypeActionRow, Components: buttons}})
}

func nextButtonRow(cycle string) []discord.Component {
	return []discord.Component{{
		Type: discord.ComponentTypeActionRow,
		Components: []discord.Component{{
			Type:     discord.ComponentTypeButton,
			Style:    discord.ButtonStyleSecondary,
			Label:    "次の問題へ ▶",
			CustomID: "quiz:next:" + cycle,
		}},
	}}
}

func cooldownRemaining(t *store.Target, now time.Time) int {
	if t.CooldownUntil == nil || !t.CooldownUntil.After(now) {
		return 0
	}
	return int(math.Ceil(t.CooldownUntil.Sub(now).Seconds()))
}
