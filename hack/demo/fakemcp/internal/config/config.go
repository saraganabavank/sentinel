// Package config reads runtime configuration from environment variables
// and loads the two JSON datasets once at startup.
package config

import (
	"log/slog"
	"os"
	"strings"
)

const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
)

type Config struct {
	// Port is the address (host:port or :port) the Streamable HTTP
	// transport listens on. Unused when Transport is "stdio".
	Port string
	// LogLevel controls slog's minimum emitted level.
	LogLevel slog.Level
	// DataDirectory holds users.json and transactions.json.
	DataDirectory string
	// Transport selects "stdio" or "http" (TransportStdio/TransportHTTP).
	Transport string
}

// Load reads PORT, LOG_LEVEL, DATA_DIRECTORY, and MCP_TRANSPORT from the
// environment, applying the same defaults a local `go run ./cmd/server`
// with no environment at all should get: stdio transport (the common case
// for Claude Desktop/MCP Inspector's own subprocess launch), info logging,
// and a DATA_DIRECTORY of "testdata" -- this repo's shared sample dataset
// (see ../../../../testdata), resolved relative to the process's working
// directory.
func Load() Config {
	return Config{
		Port:          getEnv("PORT", "8090"),
		LogLevel:      parseLevel(getEnv("LOG_LEVEL", "info")),
		DataDirectory: getEnv("DATA_DIRECTORY", "testdata"),
		Transport:     normalizeTransport(getEnv("MCP_TRANSPORT", TransportStdio)),
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseLevel(raw string) slog.Level {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DEBUG":
		return slog.LevelDebug
	case "WARN", "WARNING":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func normalizeTransport(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), TransportHTTP) {
		return TransportHTTP
	}
	return TransportStdio
}
