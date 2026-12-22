package models

import "go.mongodb.org/mongo-driver/bson/primitive"

type User struct {
	ID        primitive.ObjectID `bson:"_id,omitempty" json:"id"`
	Name      string             `bson:"name" json:"name"`
	Email     string             `bson:"email" json:"email"`
	Password  string             `bson:"password" json:"-"`
	CreatedAt int64              `bson:"created_at" json:"created_at"`
	// AIEnabled is the person's opt-in to AI weekly reflections; off unless they turn it on
	AIEnabled bool `bson:"ai_enabled" json:"ai_enabled"`
}
