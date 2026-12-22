package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"reflecta/internal/ai"
	"reflecta/internal/config"
	"reflecta/internal/controllers"
	"reflecta/internal/database"
	"reflecta/internal/server"
)

func main() {
	config.LoadEnv()

	// Refuse to start with a missing or weak secret: tokens signed with it would be forgeable
	if err := config.ValidateJWTSecret(config.GetEnv("JWT_SECRET")); err != nil {
		log.Fatal("❌ ", err)
	}

	database.ConnectMongo()

	// AI weekly reflections are opt-in per person, and only offered when a key is configured
	if key := config.GetEnv("ANTHROPIC_API_KEY"); key != "" {
		controllers.SetSummarizer(ai.NewClaude(key, ""))
		log.Println("AI weekly reflections: available (" + ai.Model + ")")
	} else {
		log.Println("AI weekly reflections: off (ANTHROPIC_API_KEY is not set)")
	}

	app := server.New()

	go func() {
		addr := ":" + config.Port()
		log.Println("Server listening on", addr)
		if err := app.Listen(addr); err != nil {
			log.Fatal("❌ Server stopped: ", err)
		}
	}()

	// Finish in-flight requests before exiting on Ctrl+C or `docker stop`
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down…")
	if err := app.ShutdownWithTimeout(10 * time.Second); err != nil {
		log.Println("⚠️ Shutdown:", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := database.DB.Client().Disconnect(ctx); err != nil {
		log.Println("⚠️ MongoDB disconnect:", err)
	}
}
