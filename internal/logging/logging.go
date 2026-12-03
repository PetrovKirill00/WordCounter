package logging

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

func Init(rawLevel string) error {
	var level slog.Level

	switch strings.ToLower(rawLevel) {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		return fmt.Errorf(
			"unknown log level: %q",
			rawLevel,
		)
	}

	handler := slog.NewTextHandler(
		os.Stderr,
		&slog.HandlerOptions{
			Level: level,

			ReplaceAttr: func(
				groups []string,
				attr slog.Attr,
			) slog.Attr {
				if len(groups) == 0 &&
					attr.Key == slog.TimeKey {

					return slog.String(
						slog.TimeKey,
						attr.Value.Time().Format("15:04:05"),
					)
				}

				return attr
			},
		},
	)

	slog.SetDefault(slog.New(handler))

	return nil
}
