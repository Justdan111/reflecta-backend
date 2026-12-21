// Package server builds the Fiber app: middleware, rate limits and routes.
package server

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"

	"reflecta/internal/database"
	"reflecta/internal/routes"
)

// authRateLimit is how many password-checking requests (login, signup, account
// deletion) one IP may make per minute, per endpoint.
const authRateLimit = 10

func New() *fiber.App {
	app := fiber.New(fiber.Config{
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	})

	// A panic in a handler becomes a 500 instead of taking the whole server down
	app.Use(recover.New())
	app.Use(logger.New())
	app.Use(limiter.New(limiter.Config{Max: 100, Expiration: time.Minute}))

	// Slow down password guessing on every endpoint that checks a password.
	// skip, when given, exempts requests that don't check one.
	authLimiter := func(skip func(*fiber.Ctx) bool) fiber.Handler {
		return limiter.New(limiter.Config{
			Max:        authRateLimit,
			Expiration: time.Minute,
			Next:       skip,
			LimitReached: func(c *fiber.Ctx) error {
				return c.Status(429).JSON(fiber.Map{"message": "Too many attempts. Please wait a minute and try again."})
			},
		})
	}
	app.Use("/api/auth/login", authLimiter(nil))
	app.Use("/api/auth/register", authLimiter(nil))
	// Account deletion re-checks the password; reading the profile does not.
	app.Use("/api/user/me", authLimiter(func(c *fiber.Ctx) bool { return c.Method() != fiber.MethodDelete }))

	app.Get("/health", health)

	routes.AuthRoutes(app)
	routes.UserRoutes(app)
	routes.ReflectionRoutes(app)

	return app
}

// health reports whether the API can reach MongoDB.
func health(c *fiber.Ctx) error {
	if database.DB == nil {
		return c.Status(503).JSON(fiber.Map{"status": "unavailable"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := database.DB.Client().Ping(ctx, nil); err != nil {
		return c.Status(503).JSON(fiber.Map{"status": "unavailable"})
	}
	return c.JSON(fiber.Map{"status": "ok"})
}
