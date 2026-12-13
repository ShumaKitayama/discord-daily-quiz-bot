package handler

import (
	"context"
	"net/http"
	"slices"

	"discord-daily-quiz-bot/internal/discord"
	"discord-daily-quiz-bot/internal/store"
	"discord-daily-quiz-bot/internal/util"
)

type cronSummary struct {
	Guilds        int `json:"guilds"`
	Resets        int `json:"resets"`
	RolesRestored int `json:"roles_restored"`
}

// HandleCronTick serves POST /cron/tick (OIDC already verified).
// It performs JST 12:00 daily resets (including crash recovery) and re-entry role reconciliation.
func (h *Handler) HandleCronTick(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := h.now()
	cycle := util.CycleDate(now)

	configs, err := h.Store.ListGuildConfigs(ctx)
	if err != nil {
		h.Logger.Error("list guild configs", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	var sum cronSummary
	sum.Guilds = len(configs)
	for _, cfg := range configs {
		if cfg.LastResetDate < cycle {
			claimed, err := h.Store.TryClaimDailyReset(ctx, cfg.GuildID, cycle, now)
			if err != nil {
				h.Logger.Error("claim daily reset", "error", err, "guild_id", cfg.GuildID)
			} else if claimed {
				sum.Resets++
				h.Logger.Info("daily reset claimed", "guild_id", cfg.GuildID, "cycle", cycle)
			}
		}

		targets, err := h.Store.ListActiveTargets(ctx, cfg.GuildID)
		if err != nil {
			h.Logger.Error("list active targets", "error", err, "guild_id", cfg.GuildID)
			continue
		}
		for i := range targets {
			t := targets[i]
			if t.CurrentDate != cycle {
				resetTargetForCycle(&t, cycle, now)
				if err := h.Store.SetTarget(ctx, t); err != nil {
					h.Logger.Error("reset target", "error", err, "user_id", t.UserID)
					continue
				}
			}
			sum.RolesRestored += h.reconcileMemberRoles(ctx, cfg, t, cycle)
		}
	}

	writeJSON(w, http.StatusOK, sum)
}

func (h *Handler) reconcileMemberRoles(ctx context.Context, cfg store.GuildConfig, t store.Target, cycle string) int {
	gm, err := h.Discord.GetGuildMember(ctx, cfg.GuildID, t.UserID)
	if discord.IsNotFound(err) {
		return 0 // user is currently outside the server
	}
	if err != nil {
		h.Logger.Warn("get guild member", "error", err, "guild_id", cfg.GuildID, "user_id", t.UserID)
		return 0
	}

	restored := 0
	if cfg.TargetRoleID != "" && !slices.Contains(gm.Roles, cfg.TargetRoleID) {
		if err := h.Discord.AddMemberRole(ctx, cfg.GuildID, t.UserID, cfg.TargetRoleID); err != nil {
			h.Logger.Warn("restore target role", "error", err, "user_id", t.UserID)
		} else {
			restored++
		}
	}
	needUnverified := !t.Cleared || t.CurrentDate != cycle
	if needUnverified && cfg.UnverifiedRoleID != "" && !slices.Contains(gm.Roles, cfg.UnverifiedRoleID) {
		if err := h.Discord.AddMemberRole(ctx, cfg.GuildID, t.UserID, cfg.UnverifiedRoleID); err != nil {
			h.Logger.Warn("restore unverified role", "error", err, "user_id", t.UserID)
		} else {
			restored++
		}
	}
	return restored
}
