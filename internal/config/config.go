package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	TelegramToken  string
	OpenRouterKeys []string
	AdminKey       string
	Models         []string
}

var defaultModels = []string{
	"meta-llama/llama-3.3-70b-instruct",
	"meta-llama/llama-3.2-3b-instruct",
	"stepfun/step-3.5-flash",
}

func Load() (*Config, error) {
	cfg := &Config{}

	cfg.TelegramToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	if cfg.TelegramToken == "" {
		return nil, fmt.Errorf("TELEGRAM_BOT_TOKEN no definido")
	}

	keysStr := os.Getenv("OPENROUTER_KEYS")
	if keysStr == "" {
		return nil, fmt.Errorf("OPENROUTER_KEYS no definido")
	}
	cfg.OpenRouterKeys = splitAndTrim(keysStr, ",")
	if len(cfg.OpenRouterKeys) == 0 {
		return nil, fmt.Errorf("OPENROUTER_KEYS vacío tras parsear")
	}

	cfg.AdminKey = os.Getenv("soyadmin")
	if cfg.AdminKey == "" {
		cfg.AdminKey = os.Getenv("ADMIN_KEY")
	}

	cfg.Models = defaultModels
	if custom := os.Getenv("AI_MODELS"); custom != "" {
		cfg.Models = splitAndTrim(custom, ",")
	}

	return cfg, nil
}

func splitAndTrim(s, sep string) []string {
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
