package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"darkmax/internal/admin"
	"darkmax/internal/auth"
	"darkmax/internal/handlers"
	"darkmax/internal/logger"
)

func main() {
	// Inicializar logger
	appLog := logger.New("logs/darkmax.log")
	appLog.Info("🚀 DarkMax IA iniciando...")

	// Inicializar almacenamiento
	store, err := auth.NewStore("data/keys.json")
	if err != nil {
		log.Fatalf("Error al cargar store: %v", err)
	}

	// Inicializar admin
	adminMgr := admin.NewManager(store, appLog)

	// Inicializar bot handler
	telegramToken := getEnv("TELEGRAM_TOKEN", "TELEGRAM_BOT_TOKEN_REDACTED")
	openRouterKey := getEnv("OPENROUTER_KEY", "OPENROUTER_KEY_7_REDACTED")

	bot, err := handlers.NewBot(telegramToken, openRouterKey, store, adminMgr, appLog)
	if err != nil {
		log.Fatalf("Error al crear bot: %v", err)
	}

	appLog.Info("✅ DarkMax IA activo y listo")

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go bot.Start()

	<-quit
	appLog.Info("🛑 DarkMax IA apagándose...")
	bot.Stop()
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}