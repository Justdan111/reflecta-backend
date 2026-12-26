package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"reflecta/internal/config"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var DB *mongo.Database

func ConnectMongo() {
	uri := config.GetEnv("MONGO_URI")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		log.Fatal("❌ Error connecting to MongoDB:", err)
	}

	// Ping the database to confirm connection
	if err := client.Ping(ctx, nil); err != nil {
		log.Fatal("❌ Could not ping MongoDB:", err)
	}

	DB = client.Database("reflecta")

	if err := EnsureIndexes(ctx, DB); err != nil {
		log.Fatal("❌ Could not create indexes:", err)
	}

	log.Println("✅ Successfully connected and pinged MongoDB")
}

// EnsureIndexes creates the indexes the app relies on. It is safe to run on every start.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	// One account per email; Register normalizes emails to lower case before saving
	if _, err := db.Collection("users").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "email", Value: 1}},
		Options: options.Index().SetUnique(true),
	}); err != nil {
		return fmt.Errorf("users.email: %w", err)
	}

	// Weekly summaries, insights and streaks all look up a user's entries by date
	if _, err := db.Collection("reflections").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "created_at", Value: -1}},
	}); err != nil {
		return fmt.Errorf("reflections.user_id_created_at: %w", err)
	}

	// Revoked tokens are removed automatically once they would have expired anyway
	if _, err := db.Collection("revoked_tokens").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.M{"expires_at": 1},
		Options: options.Index().SetExpireAfterSeconds(0),
	}); err != nil {
		return fmt.Errorf("revoked_tokens.expires_at: %w", err)
	}

	// AI reflections are looked up by person and the week's entries
	if _, err := db.Collection("ai_summaries").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "key", Value: 1}},
	}); err != nil {
		return fmt.Errorf("ai_summaries.user_id_key: %w", err)
	}

	// The daily AI limit only needs the last 24 hours of attempts
	if _, err := db.Collection("ai_usage").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.M{"at": 1},
		Options: options.Index().SetExpireAfterSeconds(24 * 60 * 60),
	}); err != nil {
		return fmt.Errorf("ai_usage.at: %w", err)
	}

	return nil
}
