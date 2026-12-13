package util

import (
	"log/slog"
	"os"
)

// NewLogger returns a Cloud Logging compatible JSON logger writing to stdout.
func NewLogger() *slog.Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			switch a.Key {
			case slog.LevelKey:
				level, ok := a.Value.Any().(slog.Level)
				if !ok {
					return a
				}
				name := level.String()
				if level == slog.LevelWarn {
					name = "WARNING"
				}
				return slog.String("severity", name)
			case slog.MessageKey:
				return slog.String("message", a.Value.String())
			}
			return a
		},
	})
	return slog.New(h)
}
