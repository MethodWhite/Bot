package main

import (
	"log"

	"darkmax/internal/bot"
	"darkmax/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Error de configuracion: %v", err)
	}

	b, err := bot.New(cfg)
	if err != nil {
		log.Fatalf("Error inicializando bot: %v", err)
	}

	b.Run()
}
