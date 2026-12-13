package store

import (
	"context"
	"errors"
	"time"
)

// Question categories.
const (
	CategoryCommon   = "common"
	CategoryJapanese = "japanese"
	CategoryMath     = "math"
)

// Default quotas and cooldown.
const (
	DefaultCommonQuota   = 3
	DefaultAcademicQuota = 5
	DefaultCooldownSec   = 15
)

// ErrNotFound is returned when a requested document does not exist.
var ErrNotFound = errors.New("not found")

// GuildConfig is stored in quiz_guild_configs/{guild_id}.
type GuildConfig struct {
	GuildID            string    `firestore:"-"`
	TargetRoleID       string    `firestore:"target_role_id"`
	UnverifiedRoleID   string    `firestore:"unverified_role_id"`
	AuthChannelID      string    `firestore:"auth_channel_id"`
	DailyCommonQuota   int       `firestore:"daily_common_quota"`
	DailyAcademicQuota int       `firestore:"daily_academic_quota"`
	WrongCooldownSec   int       `firestore:"wrong_cooldown_sec"`
	LastResetDate      string    `firestore:"last_reset_date"`
	UpdatedAt          time.Time `firestore:"updated_at"`
}

// Target is stored in quiz_targets/{guild_id}_{user_id}.
type Target struct {
	GuildID            string     `firestore:"guild_id"`
	UserID             string     `firestore:"user_id"`
	Active             bool       `firestore:"active"`
	CurrentDate        string     `firestore:"current_date"`
	Cleared            bool       `firestore:"cleared"`
	ClearedAt          *time.Time `firestore:"cleared_at"`
	CommonCorrect      int        `firestore:"common_correct"`
	JapaneseCorrect    int        `firestore:"japanese_correct"`
	MathCorrect        int        `firestore:"math_correct"`
	TotalAttempts      int        `firestore:"total_attempts"`
	AskedQuestionIDs   []string   `firestore:"asked_question_ids"`
	RecentCommonIDs    []string   `firestore:"recent_common_ids"`
	RecentAcademicIDs  []string   `firestore:"recent_academic_ids"`
	CurrentQuestionID  string     `firestore:"current_question_id"`
	CurrentChoiceOrder []int      `firestore:"current_choice_order"`
	CooldownUntil      *time.Time `firestore:"cooldown_until"`
	CreatedAt          time.Time  `firestore:"created_at"`
	UpdatedAt          time.Time  `firestore:"updated_at"`
}

// AcademicCorrect returns the sum of Japanese and Math correct answers for the current cycle.
func (t Target) AcademicCorrect() int {
	return t.JapaneseCorrect + t.MathCorrect
}

// Question is stored in quiz_questions/{question_id}.
type Question struct {
	ID           string    `json:"id" firestore:"-"`
	Category     string    `json:"category" firestore:"category"`
	Prompt       string    `json:"prompt" firestore:"prompt"`
	Choices      []string  `json:"choices" firestore:"choices"`
	CorrectIndex int       `json:"correct_index" firestore:"correct_index"`
	Explanation  string    `json:"explanation" firestore:"explanation"`
	Enabled      bool      `json:"enabled" firestore:"enabled"`
	UpdatedAt    time.Time `json:"-" firestore:"updated_at"`
}

// DailyLog is stored in quiz_daily_logs/{guild_id}_{user_id}_{cycle_date}.
type DailyLog struct {
	GuildID       string    `firestore:"guild_id"`
	UserID        string    `firestore:"user_id"`
	CycleDate     string    `firestore:"cycle_date"`
	ClearedAt     time.Time `firestore:"cleared_at"`
	TotalAttempts int       `firestore:"total_attempts"`
	TotalCorrect  int       `firestore:"total_correct"`
}

// Store abstracts Firestore persistence for handlers and cron.
type Store interface {
	GetGuildConfig(ctx context.Context, guildID string) (*GuildConfig, error)
	SetGuildConfig(ctx context.Context, cfg GuildConfig) error
	ListGuildConfigs(ctx context.Context) ([]GuildConfig, error)
	// TryClaimDailyReset atomically sets last_reset_date = cycleDate if it was < cycleDate.
	TryClaimDailyReset(ctx context.Context, guildID, cycleDate string, now time.Time) (bool, error)

	GetTarget(ctx context.Context, guildID, userID string) (*Target, error)
	SetTarget(ctx context.Context, t Target) error
	ListActiveTargets(ctx context.Context, guildID string) ([]Target, error)

	ListEnabledQuestions(ctx context.Context) ([]Question, error)
	UpsertQuestion(ctx context.Context, q Question) error
	DisableQuestion(ctx context.Context, id string, now time.Time) error

	SaveDailyLog(ctx context.Context, log DailyLog) error
}
