package models

import "go.mongodb.org/mongo-driver/v2/bson"

type User struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name      string        `bson:"name" json:"name"`
	Email     string        `bson:"email" json:"email"`
	Password  string        `bson:"password" json:"-"`
	CreatedAt int64         `bson:"created_at" json:"created_at"`
	// AIEnabled is the person's opt-in to AI weekly reflections; off unless they turn it on
	AIEnabled bool `bson:"ai_enabled" json:"ai_enabled"`
}
