package database

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// indexSpec is the part of an index listing the tests check. (mongo-driver v2 decodes
// nested documents as bson.D unless the target says otherwise, so a typed struct is clearest.)
type indexSpec struct {
	Key                bson.M `bson:"key"`
	ExpireAfterSeconds int32  `bson:"expireAfterSeconds"`
}

func testDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err == nil {
		err = client.Ping(ctx, nil)
	}
	if err != nil {
		// CI sets REQUIRE_MONGO so a missing database fails the run instead of skipping it.
		if os.Getenv("REQUIRE_MONGO") != "" {
			t.Fatalf("MongoDB not reachable at %s: %v", uri, err)
		}
		t.Skipf("MongoDB not reachable at %s: %v", uri, err)
	}
	db := client.Database(fmt.Sprintf("reflecta_test_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return db
}

func TestEnsureIndexesMakesEmailUnique(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	if err := EnsureIndexes(ctx, db); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	users := db.Collection("users")
	if _, err := users.InsertOne(ctx, bson.M{"email": "ada@example.com"}); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	_, err := users.InsertOne(ctx, bson.M{"email": "ada@example.com"})
	if !mongo.IsDuplicateKeyError(err) {
		t.Fatalf("second insert with same email: got %v, want duplicate key error", err)
	}
}

func TestEnsureIndexesIndexesReflectionsByUserAndDate(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	if err := EnsureIndexes(ctx, db); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	cursor, err := db.Collection("reflections").Indexes().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var indexes []indexSpec
	if err := cursor.All(ctx, &indexes); err != nil {
		t.Fatal(err)
	}
	for _, idx := range indexes {
		if idx.Key["user_id"] != nil && idx.Key["created_at"] != nil {
			return
		}
	}
	t.Fatalf("no {user_id, created_at} index on reflections; got %v", indexes)
}

func TestEnsureIndexesExpiresAIUsageAfterADay(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	if err := EnsureIndexes(ctx, db); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	cursor, err := db.Collection("ai_usage").Indexes().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var indexes []indexSpec
	if err := cursor.All(ctx, &indexes); err != nil {
		t.Fatal(err)
	}
	for _, idx := range indexes {
		if idx.Key["at"] != nil && idx.ExpireAfterSeconds == 24*60*60 {
			return
		}
	}
	t.Fatalf("no 24-hour TTL index on ai_usage.at; got %v", indexes)
}
