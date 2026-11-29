package main

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	discord "github.com/discordgox/discord.go"
)

// BotConfig holds runtime configuration loaded from .env and OS environment variables.
type BotConfig struct {
	Token             string
	GuildID           discord.Snowflake
	LogChannelID      discord.Snowflake
	PrivilegedIntents bool
	LogLevel          slog.Level
	WebhookPublicKey  string
	WebhookAddr       string
}

// loadDotEnv parses a .env file using Go stdlib only and sets keys not already defined
// in the process environment. Missing .env files are silently ignored.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open env file %q: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "export "); ok {
			line = strings.TrimSpace(rest)
		}
		key, val, found := strings.Cut(line, "=")
		if !found {
			return fmt.Errorf("%s:%d: invalid env entry (expected KEY=VALUE)", path, lineNo)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("%s:%d: empty env key", path, lineNo)
		}
		val = stripQuotes(strings.TrimSpace(val))
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return fmt.Errorf("setenv %q: %w", key, err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan env file %q: %w", path, err)
	}
	return nil
}

func stripQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func loadConfig(envPath string) (BotConfig, error) {
	if envPath != "" {
		if err := loadDotEnv(envPath); err != nil {
			return BotConfig{}, err
		}
	}

	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	token = strings.TrimPrefix(token, "Bot ")
	if token == "" {
		return BotConfig{}, errors.New("DISCORD_TOKEN bos: lutfen testbot/.env.example dosyasini testbot/.env olarak kopyalayip bot token'inizi girin")
	}

	cfg := BotConfig{
		Token:             token,
		PrivilegedIntents: true,
		LogLevel:          parseLogLevel(os.Getenv("DISCORD_LOG_LEVEL")),
		WebhookPublicKey:  strings.TrimSpace(os.Getenv("DISCORD_WEBHOOK_PUBLIC_KEY")),
		WebhookAddr:       strings.TrimSpace(os.Getenv("DISCORD_WEBHOOK_ADDR")),
	}

	if rawGuild := strings.TrimSpace(os.Getenv("DISCORD_GUILD_ID")); rawGuild != "" {
		gid, err := discord.ParseSnowflake(rawGuild)
		if err != nil || gid == 0 {
			return BotConfig{}, fmt.Errorf("gecersiz DISCORD_GUILD_ID %q: gecerli bir Snowflake ID olmali", rawGuild)
		}
		cfg.GuildID = gid
	}

	if rawLogChan := strings.TrimSpace(os.Getenv("DISCORD_LOG_CHANNEL_ID")); rawLogChan != "" {
		cid, err := discord.ParseSnowflake(rawLogChan)
		if err != nil || cid == 0 {
			return BotConfig{}, fmt.Errorf("gecersiz DISCORD_LOG_CHANNEL_ID %q: gecerli bir Snowflake ID olmali", rawLogChan)
		}
		cfg.LogChannelID = cid
	}

	if rawPriv := strings.TrimSpace(os.Getenv("DISCORD_PRIVILEGED_INTENTS")); rawPriv != "" {
		b, err := strconv.ParseBool(rawPriv)
		if err != nil {
			return BotConfig{}, fmt.Errorf("gecersiz DISCORD_PRIVILEGED_INTENTS %q (true/false bekleniyor)", rawPriv)
		}
		cfg.PrivilegedIntents = b
	}

	return cfg, nil
}
