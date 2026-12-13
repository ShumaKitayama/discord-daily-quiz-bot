package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"discord-daily-quiz-bot/internal/discord"
	"discord-daily-quiz-bot/internal/store"
	"discord-daily-quiz-bot/internal/util"
)

func (h *Handler) handleAdminCommand(ctx context.Context, in *discord.Interaction) discord.InteractionResponse {
	if in.Member == nil || !discord.HasManageGuild(in.Member.Permissions) {
		return ephemeralText("このコマンドはサーバー管理者（サーバー管理権限）のみ実行できます。")
	}
	sub, opts := in.SubCommand()
	switch sub {
	case "setup":
		return ephemeralText(h.adminSetup(ctx, in, opts))
	case "panel":
		return ephemeralText(h.adminPanel(ctx, in))
	case "target-add":
		return ephemeralText(h.adminTargetAdd(ctx, in, opts))
	case "target-remove":
		return ephemeralText(h.adminTargetRemove(ctx, in, opts))
	case "force-unlock":
		return ephemeralText(h.adminForceUnlock(ctx, in, opts))
	case "force-lock":
		return ephemeralText(h.adminForceLock(ctx, in, opts))
	case "status":
		return ephemeralText(h.adminStatus(ctx, in, opts))
	case "question-add":
		return ephemeralText(h.adminQuestionAdd(ctx, opts))
	case "question-disable":
		return ephemeralText(h.adminQuestionDisable(ctx, opts))
	default:
		return ephemeralText(fmt.Sprintf("不明なサブコマンドです: `%s`", sub))
	}
}

func (h *Handler) adminSetup(ctx context.Context, in *discord.Interaction, opts []discord.Option) string {
	targetRole := discord.StringOption(opts, "target_role")
	unverifiedRole := discord.StringOption(opts, "unverified_role")
	authCh := discord.StringOption(opts, "auth_channel")
	if targetRole == "" || unverifiedRole == "" || authCh == "" {
		return "target_role / unverified_role / auth_channel をすべて指定してください。"
	}
	cd := store.DefaultCooldownSec
	if v, ok := discord.IntOption(opts, "cooldown_sec"); ok && v >= 0 && v <= 300 {
		cd = v
	}

	now := h.now()
	cycle := util.CycleDate(now)
	cfg := store.GuildConfig{
		GuildID:            in.GuildID,
		TargetRoleID:       targetRole,
		UnverifiedRoleID:   unverifiedRole,
		AuthChannelID:      authCh,
		DailyCommonQuota:   store.DefaultCommonQuota,
		DailyAcademicQuota: store.DefaultAcademicQuota,
		WrongCooldownSec:   cd,
		LastResetDate:      cycle,
		UpdatedAt:          now,
	}
	if prev, err := h.Store.GetGuildConfig(ctx, in.GuildID); err == nil && prev.LastResetDate != "" {
		cfg.LastResetDate = prev.LastResetDate
	}
	if err := h.Store.SetGuildConfig(ctx, cfg); err != nil {
		h.Logger.Error("set guild config", "error", err)
		return internalErrMsg
	}
	return fmt.Sprintf("設定を保存しました！\n- 対象者ロール: <@&%s>\n- 要認証ロール: <@&%s>\n- 認証チャンネル: <#%s>\n- 誤答クールダウン: %d秒\n- 合格条件: 常識 %d問 ＋ 国語・数学 %d問（毎日 JST 12:00 リセット）\n\n次に <#%s> で `/quiz-admin panel` を実行して開始ボタンを設置してください。",
		targetRole, unverifiedRole, authCh, cd, cfg.DailyCommonQuota, cfg.DailyAcademicQuota, authCh)
}

func (h *Handler) adminPanel(ctx context.Context, in *discord.Interaction) string {
	cfg, err := h.Store.GetGuildConfig(ctx, in.GuildID)
	if errors.Is(err, store.ErrNotFound) {
		return "先に `/quiz-admin setup` を実行してください。"
	}
	if err != nil {
		h.Logger.Error("get guild config", "error", err)
		return internalErrMsg
	}
	cq, aq, cd := quotas(*cfg)
	err = h.Discord.SendMessage(ctx, cfg.AuthChannelID, discord.CreateMessageRequest{
		Embeds: []discord.Embed{{
			Title: "📚 本日の認証テスト",
			Description: fmt.Sprintf("以下の条件をクリアすると制限が解除されます。\n\n"+
				"- **常識問題**: %d問以上正解\n"+
				"- **国語・算数/数学**: 合計 %d問以上正解\n"+
				"- **誤答時**: 別問題へ差し替え（待機 %d秒）\n"+
				"- **リセット**: 毎日 日本時間 12:00\n\n"+
				"回答・進捗は他のメンバーには見えません。", cq, aq, cd),
			Color: colorInfo,
		}},
		Components: []discord.Component{{
			Type: discord.ComponentTypeActionRow,
			Components: []discord.Component{{
				Type:     discord.ComponentTypeButton,
				Style:    discord.ButtonStylePrimary,
				Label:    "📝 本日のテストを開始 / 再開する",
				CustomID: customIDStart,
			}},
		}},
	})
	if err != nil {
		h.Logger.Error("post panel", "error", err)
		return "パネルの送信に失敗しました。Botに該当チャンネルの閲覧・送信・埋め込みリンク権限があるか確認してください。"
	}
	return fmt.Sprintf("<#%s> にテスト開始パネルを設置しました。", cfg.AuthChannelID)
}

func (h *Handler) adminTargetAdd(ctx context.Context, in *discord.Interaction, opts []discord.Option) string {
	userID := discord.StringOption(opts, "user")
	if userID == "" {
		return "ユーザーを指定してください。"
	}
	cfg, err := h.Store.GetGuildConfig(ctx, in.GuildID)
	if errors.Is(err, store.ErrNotFound) {
		return "先に `/quiz-admin setup` を実行してください。"
	}
	if err != nil {
		return internalErrMsg
	}

	now := h.now()
	cycle := util.CycleDate(now)
	t, err := h.Store.GetTarget(ctx, in.GuildID, userID)
	if errors.Is(err, store.ErrNotFound) {
		t = &store.Target{
			GuildID:   in.GuildID,
			UserID:    userID,
			CreatedAt: now,
		}
	} else if err != nil {
		return internalErrMsg
	}
	t.Active = true
	resetTargetForCycle(t, cycle, now)
	if err := h.Store.SetTarget(ctx, *t); err != nil {
		return internalErrMsg
	}

	if err := h.Discord.AddMemberRole(ctx, in.GuildID, userID, cfg.TargetRoleID); err != nil {
		h.Logger.Error("add target role", "error", err)
		return "DBには登録しましたが、ロール付与に失敗しました。Botのロールが対象ロールより上位にあるか確認してください。"
	}
	if err := h.Discord.AddMemberRole(ctx, in.GuildID, userID, cfg.UnverifiedRoleID); err != nil {
		h.Logger.Error("add unverified role", "error", err)
		return "対象者ロールは付与しましたが、要認証ロールの付与に失敗しました。"
	}
	return fmt.Sprintf("<@%s> をテスト対象者に追加し、`対象者`・`要認証` ロールを付与しました。", userID)
}

func (h *Handler) adminTargetRemove(ctx context.Context, in *discord.Interaction, opts []discord.Option) string {
	userID := discord.StringOption(opts, "user")
	if userID == "" {
		return "ユーザーを指定してください。"
	}
	cfg, err := h.Store.GetGuildConfig(ctx, in.GuildID)
	if errors.Is(err, store.ErrNotFound) {
		return "先に `/quiz-admin setup` を実行してください。"
	}
	if err != nil {
		return internalErrMsg
	}

	t, err := h.Store.GetTarget(ctx, in.GuildID, userID)
	if errors.Is(err, store.ErrNotFound) {
		return "そのユーザーは対象者に登録されていません。"
	}
	if err != nil {
		return internalErrMsg
	}
	t.Active = false
	t.UpdatedAt = h.now()
	if err := h.Store.SetTarget(ctx, *t); err != nil {
		return internalErrMsg
	}
	_ = h.Discord.RemoveMemberRole(ctx, in.GuildID, userID, cfg.TargetRoleID)
	_ = h.Discord.RemoveMemberRole(ctx, in.GuildID, userID, cfg.UnverifiedRoleID)
	return fmt.Sprintf("<@%s> をテスト対象者から除外し、関連ロールを外しました。", userID)
}

func (h *Handler) adminForceUnlock(ctx context.Context, in *discord.Interaction, opts []discord.Option) string {
	userID := discord.StringOption(opts, "user")
	cfg, target, msg := h.loadQuizContext(ctx, in.GuildID, userID)
	if msg != "" {
		return msg
	}
	now := h.now()
	target.CurrentDate = util.CycleDate(now)
	target.Cleared = true
	target.ClearedAt = &now
	target.CooldownUntil = nil
	target.UpdatedAt = now
	if err := h.Store.SetTarget(ctx, *target); err != nil {
		return internalErrMsg
	}
	if err := h.Discord.RemoveMemberRole(ctx, in.GuildID, userID, cfg.UnverifiedRoleID); err != nil && !discord.IsNotFound(err) {
		return "DBは解除済みに更新しましたが、ロール剥奪に失敗しました。"
	}
	return fmt.Sprintf("<@%s> の本日の制限を強制解除しました。", userID)
}

func (h *Handler) adminForceLock(ctx context.Context, in *discord.Interaction, opts []discord.Option) string {
	userID := discord.StringOption(opts, "user")
	cfg, target, msg := h.loadQuizContext(ctx, in.GuildID, userID)
	if msg != "" {
		return msg
	}
	now := h.now()
	resetTargetForCycle(target, util.CycleDate(now), now)
	if err := h.Store.SetTarget(ctx, *target); err != nil {
		return internalErrMsg
	}
	if err := h.Discord.AddMemberRole(ctx, in.GuildID, userID, cfg.UnverifiedRoleID); err != nil {
		return "DBは未クリアにリセットしましたが、ロール付与に失敗しました。"
	}
	return fmt.Sprintf("<@%s> を強制的に再認証状態にしました。", userID)
}

func (h *Handler) adminStatus(ctx context.Context, in *discord.Interaction, opts []discord.Option) string {
	userID := discord.StringOption(opts, "user")
	if userID != "" {
		cfg, t, msg := h.loadQuizContext(ctx, in.GuildID, userID)
		if msg != "" {
			return msg
		}
		cq, aq, _ := quotas(*cfg)
		state := "未クリア"
		if t.Cleared && t.CurrentDate == util.CycleDate(h.now()) {
			state = "クリア済み"
		}
		return fmt.Sprintf("<@%s> の状態（サイクル `%s`）: **%s** | 常識 %d/%d | 国数 %d/%d | 試行 %d回",
			userID, t.CurrentDate, state, t.CommonCorrect, cq, t.AcademicCorrect(), aq, t.TotalAttempts)
	}

	targets, err := h.Store.ListActiveTargets(ctx, in.GuildID)
	if err != nil {
		return internalErrMsg
	}
	if len(targets) == 0 {
		return "現在アクティブな対象者はいません。"
	}
	cycle := util.CycleDate(h.now())
	var sb strings.Builder
	fmt.Fprintf(&sb, "アクティブな対象者一覧（サイクル `%s` / %d名）\n", cycle, len(targets))
	for _, t := range targets {
		state := "🔒 未クリア"
		if t.Cleared && t.CurrentDate == cycle {
			state = "✅ クリア"
		}
		fmt.Fprintf(&sb, "- <@%s>: %s（常識 %d / 国数 %d）\n", t.UserID, state, t.CommonCorrect, t.AcademicCorrect())
	}
	return sb.String()
}

func (h *Handler) adminQuestionAdd(ctx context.Context, opts []discord.Option) string {
	id := strings.TrimSpace(discord.StringOption(opts, "id"))
	cat := discord.StringOption(opts, "category")
	prompt := strings.TrimSpace(discord.StringOption(opts, "prompt"))
	c1 := strings.TrimSpace(discord.StringOption(opts, "choice1"))
	c2 := strings.TrimSpace(discord.StringOption(opts, "choice2"))
	c3 := strings.TrimSpace(discord.StringOption(opts, "choice3"))
	c4 := strings.TrimSpace(discord.StringOption(opts, "choice4"))
	ans, ok := discord.IntOption(opts, "answer")
	exp := strings.TrimSpace(discord.StringOption(opts, "explanation"))

	if id == "" || prompt == "" || c1 == "" || c2 == "" || c3 == "" || c4 == "" || !ok || ans < 1 || ans > 4 {
		return "必須項目が不足しているか、answer が 1〜4 の範囲外です。"
	}
	if cat != store.CategoryCommon && cat != store.CategoryJapanese && cat != store.CategoryMath {
		return "category は common / japanese / math のいずれかを指定してください。"
	}
	err := h.Store.UpsertQuestion(ctx, store.Question{
		ID:           id,
		Category:     cat,
		Prompt:       prompt,
		Choices:      []string{c1, c2, c3, c4},
		CorrectIndex: ans - 1,
		Explanation:  exp,
		Enabled:      true,
		UpdatedAt:    h.now(),
	})
	if err != nil {
		h.Logger.Error("upsert question", "error", err)
		return internalErrMsg
	}
	return fmt.Sprintf("問題 `%s`（%s）を登録・更新しました。", id, categoryLabel(cat))
}

func (h *Handler) adminQuestionDisable(ctx context.Context, opts []discord.Option) string {
	id := strings.TrimSpace(discord.StringOption(opts, "id"))
	if id == "" {
		return "問題IDを指定してください。"
	}
	err := h.Store.DisableQuestion(ctx, id, h.now())
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Sprintf("問題ID `%s` が見つかりません。", id)
	}
	if err != nil {
		h.Logger.Error("disable question", "error", err)
		return internalErrMsg
	}
	return fmt.Sprintf("問題 `%s` を無効化しました。", id)
}
