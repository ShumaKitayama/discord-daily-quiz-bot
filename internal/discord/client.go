package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// DefaultBaseURL is the Discord REST API v10 base URL.
const DefaultBaseURL = "https://discord.com/api/v10"

const maxRateLimitRetries = 3

// API is the subset of Discord REST operations used by the bot.
type API interface {
	GetGuildMember(ctx context.Context, guildID, userID string) (*GuildMember, error)
	AddMemberRole(ctx context.Context, guildID, userID, roleID string) error
	RemoveMemberRole(ctx context.Context, guildID, userID, roleID string) error
	SendMessage(ctx context.Context, channelID string, req CreateMessageRequest) error
}

// APIError is a non-2xx Discord response.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("discord api error: status=%d body=%s", e.StatusCode, e.Body)
}

// IsNotFound reports HTTP 404.
func (e *APIError) IsNotFound() bool { return e.StatusCode == http.StatusNotFound }

// IsNotFound reports whether err is a Discord 404.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.IsNotFound()
}

// Client implements API over net/http with rate-limit handling.
type Client struct {
	token   string
	baseURL string
	http    *http.Client
	sleep   func(context.Context, time.Duration) error
}

// NewClient creates a Discord REST client.
func NewClient(token, baseURL string, hc *http.Client) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{token: token, baseURL: baseURL, http: hc, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

type rateLimitBody struct {
	RetryAfter float64 `json:"retry_after"`
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
	}

	for attempt := 0; attempt <= maxRateLimitRetries; attempt++ {
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bot "+c.token)
		req.Header.Set("User-Agent", "DiscordBot (discord-daily-quiz-bot, 1.0)")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("discord request: %w", err)
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxRateLimitRetries {
			wait := parseRetryAfter(resp.Header.Get("Retry-After"), data)
			if err := c.sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{StatusCode: resp.StatusCode, Body: string(data)}
		}

		// Proactively pace if the bucket is exhausted.
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			if sec, err := strconv.ParseFloat(resp.Header.Get("X-RateLimit-Reset-After"), 64); err == nil && sec > 0 && sec <= 10 {
				if err := c.sleep(ctx, time.Duration(sec*float64(time.Second))); err != nil {
					return err
				}
			}
		}

		if out != nil && len(data) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return fmt.Errorf("decode response: %w", err)
			}
		}
		return nil
	}
	return errors.New("discord rate limit retries exhausted")
}

func parseRetryAfter(header string, body []byte) time.Duration {
	var rl rateLimitBody
	if json.Unmarshal(body, &rl) == nil && rl.RetryAfter > 0 {
		return time.Duration(rl.RetryAfter * float64(time.Second))
	}
	if sec, err := strconv.ParseFloat(header, 64); err == nil && sec > 0 {
		return time.Duration(sec * float64(time.Second))
	}
	return time.Second
}

// GetGuildMember fetches a guild member (returns 404 if the user left the guild).
func (c *Client) GetGuildMember(ctx context.Context, guildID, userID string) (*GuildMember, error) {
	var gm GuildMember
	if err := c.do(ctx, http.MethodGet, "/guilds/"+guildID+"/members/"+userID, nil, &gm); err != nil {
		return nil, err
	}
	return &gm, nil
}

// AddMemberRole adds a role to a guild member.
func (c *Client) AddMemberRole(ctx context.Context, guildID, userID, roleID string) error {
	return c.do(ctx, http.MethodPut, "/guilds/"+guildID+"/members/"+userID+"/roles/"+roleID, nil, nil)
}

// RemoveMemberRole removes a role from a guild member.
func (c *Client) RemoveMemberRole(ctx context.Context, guildID, userID, roleID string) error {
	return c.do(ctx, http.MethodDelete, "/guilds/"+guildID+"/members/"+userID+"/roles/"+roleID, nil, nil)
}

// SendMessage posts a message to a channel.
func (c *Client) SendMessage(ctx context.Context, channelID string, req CreateMessageRequest) error {
	return c.do(ctx, http.MethodPost, "/channels/"+channelID+"/messages", req, nil)
}
