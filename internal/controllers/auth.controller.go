package controllers

import (
	"context"
	"errors"
	"reflecta/internal/database"
	"reflecta/internal/models"
	"reflecta/internal/utils"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"golang.org/x/crypto/bcrypt"
)

// authRequest is the body accepted by Register and Login. It is kept separate from
// models.User because that model hides Password from JSON (json:"-"), which made the
// password silently parse as "".
type authRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func Register(c *fiber.Ctx) error {
	var body authRequest
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid input"})
	}

	name := strings.TrimSpace(body.Name)
	email := utils.NormalizeEmail(body.Email)

	if err := utils.ValidateName(name); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": err.Error()})
	}
	if err := utils.ValidateEmail(email); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": err.Error()})
	}
	if err := utils.ValidatePassword(body.Password); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": err.Error()})
	}

	collection := database.DB.Collection("users")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Check if email already exists
	err := collection.FindOne(ctx, bson.M{"email": email}).Err()
	if err == nil {
		return c.Status(409).JSON(fiber.Map{"message": "Email already exists"})
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return c.Status(500).JSON(fiber.Map{"message": "User creation failed"})
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), 12)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "User creation failed"})
	}

	user := models.User{
		ID:        primitive.NewObjectID(),
		Name:      name,
		Email:     email,
		Password:  string(hash),
		CreatedAt: time.Now().Unix(),
	}

	if _, err = collection.InsertOne(ctx, user); err != nil {
		// The unique index on email catches two signups racing past the check above
		if mongo.IsDuplicateKeyError(err) {
			return c.Status(409).JSON(fiber.Map{"message": "Email already exists"})
		}
		return c.Status(500).JSON(fiber.Map{"message": "User creation failed"})
	}

	token, err := utils.GenerateToken(user.ID.Hex())
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "User creation failed"})
	}

	return c.JSON(fiber.Map{
		"token": token,
		"user": fiber.Map{
			"id":    user.ID.Hex(),
			"name":  user.Name,
			"email": user.Email,
		},
	})
}

func Login(c *fiber.Ctx) error {
	var body authRequest
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid input"})
	}

	email := utils.NormalizeEmail(body.Email)
	if email == "" || body.Password == "" {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid credentials"})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var user models.User
	err := database.DB.Collection("users").FindOne(ctx, bson.M{"email": email}).Decode(&user)
	if err != nil {
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return c.Status(500).JSON(fiber.Map{"message": "Login failed"})
		}
		return c.Status(400).JSON(fiber.Map{"message": "Invalid credentials"})
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(body.Password)); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid credentials"})
	}

	token, err := utils.GenerateToken(user.ID.Hex())
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Login failed"})
	}

	return c.JSON(fiber.Map{
		"token": token,
		"user": fiber.Map{
			"id":    user.ID.Hex(),
			"name":  user.Name,
			"email": user.Email,
		},
	})
}

func GetProfile(c *fiber.Ctx) error {
	userID := c.Locals("user_id").(string)

	objectID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid user ID"})
	}

	collection := database.DB.Collection("users")

	var user models.User
	err = collection.FindOne(context.Background(), bson.M{"_id": objectID}).Decode(&user)

	if err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "User not found"})
	}

	return c.JSON(fiber.Map{
		"id":    user.ID.Hex(),
		"name":  user.Name,
		"email": user.Email,
	})
}

func Logout(c *fiber.Ctx) error {
	tokenString := c.Locals("token").(string)
	claims := c.Locals("claims").(jwt.MapClaims)

	// Keep the revocation until the token would have expired on its own
	expiresAt := time.Now().Add(48 * time.Hour)
	if exp, err := claims.GetExpirationTime(); err == nil && exp != nil {
		expiresAt = exp.Time
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := database.DB.Collection("revoked_tokens").InsertOne(ctx, bson.M{
		"token_hash": utils.HashToken(tokenString),
		"expires_at": expiresAt,
	})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Logout failed"})
	}

	return c.JSON(fiber.Map{"message": "Logged out successfully"})
}
