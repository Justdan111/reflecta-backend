package middleware

import (
	"context"
	"strings"
	"time"

	"reflecta/internal/config"
	"reflecta/internal/database"
	"reflecta/internal/utils"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func sessionExpired(c fiber.Ctx) error {
	return c.Status(401).JSON(fiber.Map{"message": "Session expired. Please log in again."})
}

func AuthMiddleware(c fiber.Ctx) error {
	authHeader := c.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return c.Status(401).JSON(fiber.Map{"message": "Missing token"})
	}
	tokenString := strings.TrimPrefix(authHeader, "Bearer ")

	secret := []byte(config.GetEnv("JWT_SECRET"))
	token, err := jwt.Parse(tokenString,
		func(t *jwt.Token) (interface{}, error) { return secret, nil },
		// Only accept the method we sign with, and require an expiry
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return sessionExpired(c)
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return sessionExpired(c)
	}
	userID, ok := claims["user_id"].(string)
	if !ok || userID == "" {
		return sessionExpired(c)
	}

	// Reject tokens that were revoked by logout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	count, err := database.DB.Collection("revoked_tokens").CountDocuments(ctx, bson.M{"token_hash": utils.HashToken(tokenString)})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Could not verify session"})
	}
	if count > 0 {
		return sessionExpired(c)
	}

	c.Locals("user_id", userID)
	c.Locals("token", tokenString)
	c.Locals("claims", claims)

	return c.Next()
}
