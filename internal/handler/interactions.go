package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"discord-daily-quiz-bot/internal/discord"
	"discord-daily-quiz-bot/internal/store"
)

const internalErrMsg = "内部エラーが発生しました。しばらくしてからもう一度お試しください。"

// Handler serves Discord interactions and the cron tick.
type Handler struct {
	Store   store.Store
	Discord discord.API
	Logger  *slog.Logger
	Now     func() time.Time
}

// New creates a Handler using the real clock.
func New(s store.Store, d discord.API, l *slog.Logger) *Handler {
	return &Handler{Store: s, Discord: d, Logger: l, Now: time.Now}
}

func (h *Handler) now() time.Time { return h.Now().UTC() }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ephemeralText(content string) discord.InteractionResponse {
	return discord.InteractionResponse{
		Type: discord.CallbackTypeChannelMessageWithSource,
		Data: &discord.InteractionResponseData{
			Content:         content,
			Flags:           discord.MessageFlagEphemeral,
			AllowedMentions: &discord.AllowedMentions{Parse: []string{}},
		},
	}
}

func ephemeralEmbed(cbType int, embed discord.Embed, comps []discord.Component) discord.InteractionResponse {
	return discord.InteractionResponse{
		Type: cbType,
		Data: &discord.InteractionResponseData{
			Embeds:          []discord.Embed{embed},
			Components:      comps,
			Flags:           discord.MessageFlagEphemeral,
			AllowedMentions: &discord.AllowedMentions{Parse: []string{}},
		},
	}
}

// HandleInteractions serves POST /interactions (signature already verified).
func (h *Handler) HandleInteractions(w http.ResponseWriter, r *http.Request) {
	var in discord.Interaction
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch in.Type {
	case discord.InteractionTypePing:
		writeJSON(w, http.StatusOK, discord.InteractionResponse{Type: discord.CallbackTypePong})
	case discord.InteractionTypeApplicationCommand:
		writeJSON(w, http.StatusOK, h.handleCommand(r.Context(), &in))
	case discord.InteractionTypeMessageComponent:
		writeJSON(w, http.StatusOK, h.handleComponent(r.Context(), &in))
	default:
		http.Error(w, "unsupported interaction", http.StatusBadRequest)
	}
}

func (h *Handler) handleCommand(ctx context.Context, in *discord.Interaction) discord.InteractionResponse {
	if in.Data == nil || in.Data.Name != "quiz-admin" {
		return ephemeralText("未対応のコマンドです。")
	}
	if in.GuildID == "" || in.UserID() == "" {
		return ephemeralText("このコマンドはサーバー内でのみ使用できます。")
	}
	return h.handleAdminCommand(ctx, in)
}

func (h *Handler) handleComponent(ctx context.Context, in *discord.Interaction) discord.InteractionResponse {
	if in.GuildID == "" || in.UserID() == "" || in.Data == nil {
		return ephemeralText("サーバー内でのみ操作できます。")
	}
	cid := in.Data.CustomID
	switch {
	case cid == customIDStart:
		return h.handleStart(ctx, in)
	case strings.HasPrefix(cid, "quiz:ans:"):
		return h.handleAnswer(ctx, in)
	case strings.HasPrefix(cid, "quiz:next:"):
		return h.handleNext(ctx, in)
	default:
		return ephemeralText("不明なボタン操作です。")
	}
}
