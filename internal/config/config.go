package config

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port             string
	ApplicationID    string
	PublicKey        ed25519.PublicKey
	BotToken         string
	CloudRunURL      string // OIDC audience for /cron/tick
	SchedulerSAEmail string
	ProjectID        string
	DisableCronAuth  bool
}

// Load reads and validates configuration for the server.
func Load() (*Config, error) {
	c := &Config{
		Port:             getenv("PORT", "8080"),
		ApplicationID:    os.Getenv("DISCORD_APPLICATION_ID"),
		BotToken:         os.Getenv("DISCORD_BOT_TOKEN"),
		CloudRunURL:      os.Getenv("CLOUD_RUN_URL"),
		SchedulerSAEmail: os.Getenv("SCHEDULER_SA_EMAIL"),
		ProjectID:        os.Getenv("GOOGLE_CLOUD_PROJECT"),
		DisableCronAuth:  strings.EqualFold(os.Getenv("DISABLE_CRON_AUTH"), "true"),
	}

	var errs []error
	pk, err := hex.DecodeString(os.Getenv("DISCORD_PUBLIC_KEY"))
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("DISCORD_PUBLIC_KEY must be hex: %w", err))
	case len(pk) != ed25519.PublicKeySize:
		errs = append(errs, fmt.Errorf("DISCORD_PUBLIC_KEY must be %d bytes (64 hex chars)", ed25519.PublicKeySize))
	default:
		c.PublicKey = ed25519.PublicKey(pk)
	}
	if c.BotToken == "" {
		errs = append(errs, errors.New("DISCORD_BOT_TOKEN is required"))
	}
	if c.ProjectID == "" {
		errs = append(errs, errors.New("GOOGLE_CLOUD_PROJECT is required"))
	}
	if !c.DisableCronAuth {
		if c.CloudRunURL == "" {
			errs = append(errs, errors.New("CLOUD_RUN_URL is required unless DISABLE_CRON_AUTH=true"))
		}
		if c.SchedulerSAEmail == "" {
			errs = append(errs, errors.New("SCHEDULER_SA_EMAIL is required unless DISABLE_CRON_AUTH=true"))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return c, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
