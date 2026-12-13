package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	colGuildConfigs = "quiz_guild_configs"
	colTargets      = "quiz_targets"
	colQuestions    = "quiz_questions"
	colDailyLogs    = "quiz_daily_logs"

	questionCacheTTL = 5 * time.Minute
)

// Firestore implements Store on Cloud Firestore with a short in-memory question cache.
type Firestore struct {
	client *firestore.Client

	mu        sync.RWMutex
	qCache    []Question
	qCachedAt time.Time
}

// NewFirestore wraps a Firestore client.
func NewFirestore(c *firestore.Client) *Firestore { return &Firestore{client: c} }

var _ Store = (*Firestore)(nil)

func targetKey(guildID, userID string) string { return guildID + "_" + userID }

func (f *Firestore) GetGuildConfig(ctx context.Context, guildID string) (*GuildConfig, error) {
	snap, err := f.client.Collection(colGuildConfigs).Doc(guildID).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get guild config: %w", err)
	}
	var c GuildConfig
	if err := snap.DataTo(&c); err != nil {
		return nil, fmt.Errorf("decode guild config: %w", err)
	}
	c.GuildID = snap.Ref.ID
	return &c, nil
}

func (f *Firestore) SetGuildConfig(ctx context.Context, cfg GuildConfig) error {
	if _, err := f.client.Collection(colGuildConfigs).Doc(cfg.GuildID).Set(ctx, cfg); err != nil {
		return fmt.Errorf("set guild config: %w", err)
	}
	return nil
}

func (f *Firestore) ListGuildConfigs(ctx context.Context) ([]GuildConfig, error) {
	it := f.client.Collection(colGuildConfigs).Documents(ctx)
	defer it.Stop()
	var out []GuildConfig
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("list guild configs: %w", err)
		}
		var c GuildConfig
		if err := snap.DataTo(&c); err != nil {
			return nil, fmt.Errorf("decode guild config: %w", err)
		}
		c.GuildID = snap.Ref.ID
		out = append(out, c)
	}
}

func (f *Firestore) TryClaimDailyReset(ctx context.Context, guildID, cycleDate string, now time.Time) (bool, error) {
	ref := f.client.Collection(colGuildConfigs).Doc(guildID)
	claimed := false
	err := f.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if status.Code(err) == codes.NotFound {
			return nil
		}
		if err != nil {
			return err
		}
		var c GuildConfig
		if err := snap.DataTo(&c); err != nil {
			return err
		}
		if c.LastResetDate >= cycleDate {
			return nil
		}
		if err := tx.Update(ref, []firestore.Update{
			{Path: "last_reset_date", Value: cycleDate},
			{Path: "updated_at", Value: now},
		}); err != nil {
			return err
		}
		claimed = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("claim daily reset: %w", err)
	}
	return claimed, nil
}

func (f *Firestore) GetTarget(ctx context.Context, guildID, userID string) (*Target, error) {
	snap, err := f.client.Collection(colTargets).Doc(targetKey(guildID, userID)).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get target: %w", err)
	}
	var t Target
	if err := snap.DataTo(&t); err != nil {
		return nil, fmt.Errorf("decode target: %w", err)
	}
	return &t, nil
}

func (f *Firestore) SetTarget(ctx context.Context, t Target) error {
	if _, err := f.client.Collection(colTargets).Doc(targetKey(t.GuildID, t.UserID)).Set(ctx, t); err != nil {
		return fmt.Errorf("set target: %w", err)
	}
	return nil
}

func (f *Firestore) ListActiveTargets(ctx context.Context, guildID string) ([]Target, error) {
	it := f.client.Collection(colTargets).
		Where("guild_id", "==", guildID).
		Where("active", "==", true).
		Documents(ctx)
	defer it.Stop()
	var out []Target
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("list active targets: %w", err)
		}
		var t Target
		if err := snap.DataTo(&t); err != nil {
			return nil, fmt.Errorf("decode target: %w", err)
		}
		out = append(out, t)
	}
}

func (f *Firestore) ListEnabledQuestions(ctx context.Context) ([]Question, error) {
	f.mu.RLock()
	if len(f.qCache) > 0 && time.Since(f.qCachedAt) < questionCacheTTL {
		cp := make([]Question, len(f.qCache))
		copy(cp, f.qCache)
		f.mu.RUnlock()
		return cp, nil
	}
	f.mu.RUnlock()

	it := f.client.Collection(colQuestions).Where("enabled", "==", true).Documents(ctx)
	defer it.Stop()
	var out []Question
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("list questions: %w", err)
		}
		var q Question
		if err := snap.DataTo(&q); err != nil {
			return nil, fmt.Errorf("decode question: %w", err)
		}
		q.ID = snap.Ref.ID
		out = append(out, q)
	}

	f.mu.Lock()
	f.qCache = make([]Question, len(out))
	copy(f.qCache, out)
	f.qCachedAt = time.Now()
	f.mu.Unlock()
	return out, nil
}

func (f *Firestore) invalidateQuestionCache() {
	f.mu.Lock()
	f.qCache = nil
	f.qCachedAt = time.Time{}
	f.mu.Unlock()
}

func (f *Firestore) UpsertQuestion(ctx context.Context, q Question) error {
	if _, err := f.client.Collection(colQuestions).Doc(q.ID).Set(ctx, q); err != nil {
		return fmt.Errorf("upsert question: %w", err)
	}
	f.invalidateQuestionCache()
	return nil
}

func (f *Firestore) DisableQuestion(ctx context.Context, id string, now time.Time) error {
	ref := f.client.Collection(colQuestions).Doc(id)
	_, err := ref.Update(ctx, []firestore.Update{
		{Path: "enabled", Value: false},
		{Path: "updated_at", Value: now},
	})
	if status.Code(err) == codes.NotFound {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("disable question: %w", err)
	}
	f.invalidateQuestionCache()
	return nil
}

func (f *Firestore) SaveDailyLog(ctx context.Context, log DailyLog) error {
	key := fmt.Sprintf("%s_%s_%s", log.GuildID, log.UserID, log.CycleDate)
	if _, err := f.client.Collection(colDailyLogs).Doc(key).Set(ctx, log); err != nil {
		return fmt.Errorf("save daily log: %w", err)
	}
	return nil
}
