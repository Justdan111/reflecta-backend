package controllers

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"golang.org/x/crypto/bcrypt"

	"reflecta/internal/database"
	"reflecta/internal/models"
	"reflecta/internal/utils"
)

const (
	defaultPageSize = 20
	maxPageSize     = 100
)

var errSessionExpired = fiber.Map{"message": "Session expired. Please log in again."}

// currentUserID reads the user set by the auth middleware.
func currentUserID(c *fiber.Ctx) (primitive.ObjectID, bool) {
	s, _ := c.Locals("user_id").(string)
	uid, err := primitive.ObjectIDFromHex(s)
	return uid, err == nil
}

// parseLimit turns the ?limit= query into a page size between 1 and maxPageSize.
func parseLimit(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return defaultPageSize
	}
	if n > maxPageSize {
		return maxPageSize
	}
	return n
}

func reflectionJSON(r models.Reflection) fiber.Map {
	return fiber.Map{
		"id":        r.ID.Hex(),
		"mood":      r.Mood,
		"note":      r.Note,
		"createdAt": r.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// ownReflectionFilter matches reflection id only if it belongs to uid. A malformed
// id matches nothing, so callers answer 404 either way and never reveal whether
// another user's reflection exists.
func ownReflectionFilter(uid primitive.ObjectID, id string) bson.M {
	oid, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		oid = primitive.NilObjectID
	}
	return bson.M{"_id": oid, "user_id": uid}
}

// ListReflections returns the user's reflections newest first, a page at a time.
// Pass the previous page's nextCursor as ?cursor= to get the next page.
func ListReflections(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	limit := parseLimit(c.Query("limit"))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	coll := database.DB.Collection("reflections")

	filter := bson.M{"user_id": uid}
	if cursor := c.Query("cursor"); cursor != "" {
		var last models.Reflection
		if err := coll.FindOne(ctx, ownReflectionFilter(uid, cursor)).Decode(&last); err != nil {
			return c.Status(400).JSON(fiber.Map{"message": "Invalid cursor"})
		}
		// Strictly after the cursor in (created_at desc, _id desc) order
		filter["$or"] = bson.A{
			bson.M{"created_at": bson.M{"$lt": last.CreatedAt}},
			bson.M{"created_at": last.CreatedAt, "_id": bson.M{"$lt": last.ID}},
		}
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(int64(limit + 1))
	cur, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load reflections"})
	}
	var rows []models.Reflection
	if err := cur.All(ctx, &rows); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to load reflections"})
	}

	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[len(rows)-1].ID.Hex()
	}
	items := make([]fiber.Map, 0, len(rows))
	for _, r := range rows {
		items = append(items, reflectionJSON(r))
	}
	return c.JSON(fiber.Map{"items": items, "nextCursor": next})
}

// UpdateReflection changes the mood and note of one of the user's reflections.
func UpdateReflection(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	var body struct {
		Mood int    `json:"mood"`
		Note string `json:"note"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": "Invalid input"})
	}
	if err := utils.ValidateMood(body.Mood); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": err.Error()})
	}
	if err := utils.ValidateNote(body.Note); err != nil {
		return c.Status(400).JSON(fiber.Map{"message": err.Error()})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var updated models.Reflection
	err := database.DB.Collection("reflections").FindOneAndUpdate(ctx,
		ownReflectionFilter(uid, c.Params("id")),
		bson.M{"$set": bson.M{"mood": body.Mood, "note": body.Note}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if err == mongo.ErrNoDocuments {
		return c.Status(404).JSON(fiber.Map{"message": "Reflection not found"})
	}
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to update reflection"})
	}
	return c.JSON(reflectionJSON(updated))
}

// DeleteReflection removes one of the user's reflections.
func DeleteReflection(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := database.DB.Collection("reflections").DeleteOne(ctx, ownReflectionFilter(uid, c.Params("id")))
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete reflection"})
	}
	if res.DeletedCount == 0 {
		return c.Status(404).JSON(fiber.Map{"message": "Reflection not found"})
	}
	return c.JSON(fiber.Map{"deleted": 1})
}

// DeleteAllReflections removes every reflection the user has, keeping the account.
func DeleteAllReflections(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := database.DB.Collection("reflections").DeleteMany(ctx, bson.M{"user_id": uid})
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete reflections"})
	}
	// An AI reflection is written from the entries, so it goes with them
	if err := deleteAISummaries(ctx, uid); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete reflections"})
	}
	return c.JSON(fiber.Map{"deleted": res.DeletedCount})
}

// ExportReflections returns everything stored for the user as a JSON download.
func ExportReflections(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var user models.User
	if err := database.DB.Collection("users").FindOne(ctx, bson.M{"_id": uid}).Decode(&user); err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "User not found"})
	}

	cur, err := database.DB.Collection("reflections").Find(ctx, bson.M{"user_id": uid},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}))
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Export failed"})
	}
	var rows []models.Reflection
	if err := cur.All(ctx, &rows); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Export failed"})
	}
	items := make([]fiber.Map, 0, len(rows))
	for _, r := range rows {
		items = append(items, reflectionJSON(r))
	}

	now := time.Now().UTC()
	c.Set(fiber.HeaderContentDisposition, fmt.Sprintf(`attachment; filename="reflecta-export-%s.json"`, now.Format("2006-01-02")))
	return c.JSON(fiber.Map{
		"exportedAt": now.Format(time.RFC3339),
		"user": fiber.Map{
			"name":      user.Name,
			"email":     user.Email,
			"createdAt": time.Unix(user.CreatedAt, 0).UTC().Format(time.RFC3339),
		},
		"reflections": items,
	})
}

// DeleteAccount permanently removes the user and all their reflections, after
// checking their password, and revokes the session that made the request.
func DeleteAccount(c *fiber.Ctx) error {
	uid, ok := currentUserID(c)
	if !ok {
		return c.Status(401).JSON(errSessionExpired)
	}
	var body struct {
		Password string `json:"password"`
	}
	_ = c.BodyParser(&body)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	users := database.DB.Collection("users")

	var user models.User
	if err := users.FindOne(ctx, bson.M{"_id": uid}).Decode(&user); err != nil {
		return c.Status(404).JSON(fiber.Map{"message": "User not found"})
	}
	if body.Password == "" || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(body.Password)) != nil {
		return c.Status(403).JSON(fiber.Map{"message": "Password is incorrect"})
	}

	// Reflections first: if removing the account then fails, a retry still works and
	// no journal entries are left behind without an owner.
	if _, err := database.DB.Collection("reflections").DeleteMany(ctx, bson.M{"user_id": uid}); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete account"})
	}
	if err := deleteAISummaries(ctx, uid); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete account"})
	}
	if _, err := database.DB.Collection("ai_usage").DeleteMany(ctx, bson.M{"user_id": uid}); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete account"})
	}
	if _, err := users.DeleteOne(ctx, bson.M{"_id": uid}); err != nil {
		return c.Status(500).JSON(fiber.Map{"message": "Failed to delete account"})
	}

	token, _ := c.Locals("token").(string)
	claims, _ := c.Locals("claims").(jwt.MapClaims)
	_ = revokeToken(ctx, token, claims)

	return c.JSON(fiber.Map{"message": "Account deleted"})
}

// revokeToken blocks a session token until it would have expired on its own.
func revokeToken(ctx context.Context, token string, claims jwt.MapClaims) error {
	if token == "" {
		return nil
	}
	expiresAt := time.Now().Add(48 * time.Hour)
	if claims != nil {
		if exp, err := claims.GetExpirationTime(); err == nil && exp != nil {
			expiresAt = exp.Time
		}
	}
	_, err := database.DB.Collection("revoked_tokens").InsertOne(ctx, bson.M{
		"token_hash": utils.HashToken(token),
		"expires_at": expiresAt,
	})
	return err
}
