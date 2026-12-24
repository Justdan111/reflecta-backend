package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type Reflection struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	UserID    bson.ObjectID `bson:"user_id" json:"user_id"`
	Mood      int           `bson:"mood" json:"mood"`
	Note      string        `bson:"note" json:"note"`
	Date      time.Time     `bson:"date" json:"date"`
	CreatedAt time.Time     `bson:"created_at" json:"created_at"`
}
