package config

import (
	"errors"
	"log"
	"os"

	"github.com/joho/godotenv"
)

func LoadEnv() {
	err := godotenv.Load()
	if err != nil {
		log.Println("⚠️ No .env file found, using environment variables")
	}
}

func GetEnv(key string) string {
	return os.Getenv(key)
}

// Port returns the port to listen on, from PORT, defaulting to 4000.
func Port() string {
	if p := os.Getenv("PORT"); p != "" {
		return p
	}
	return "4000"
}

// ValidateJWTSecret rejects secrets that would make tokens forgeable: empty, short,
// or the placeholder from .env.example.
func ValidateJWTSecret(secret string) error {
	if secret == "" || secret == "JWT_SECRET" {
		return errors.New("JWT_SECRET is not set")
	}
	if len(secret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 characters (try: openssl rand -hex 32)")
	}
	return nil
}
