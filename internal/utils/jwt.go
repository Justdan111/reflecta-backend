package utils

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"reflecta/internal/config"
)

func GenerateToken(userID string) (string, error) {
	secret := config.GetEnv("JWT_SECRET")

	// A random ID makes every token unique. Revocation is by token, so without it a login
	// in the same second as a logout would reissue the token that was just revoked.
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	now := time.Now()
	claims := jwt.MapClaims{
		"user_id": userID,
		"jti":     hex.EncodeToString(id),
		"iat":     now.Unix(),
		"exp":     now.Add(48 * time.Hour).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	return token.SignedString([]byte(secret))
}
