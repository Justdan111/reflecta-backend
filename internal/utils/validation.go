package utils

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"
)

func ValidateMood(mood int) error {
	if mood < 1 || mood > 5 {
		return errors.New("mood must be between 1 and 5")
	}
	return nil
}

// NormalizeEmail trims and lower-cases an email so lookups are case-insensitive.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidateEmail expects an already-normalized email.
func ValidateEmail(email string) error {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return errors.New("Please enter a valid email address")
	}
	return nil
}

// ValidatePassword enforces a minimum length, and bcrypt's 72-byte maximum.
func ValidatePassword(password string) error {
	if len(password) < 8 {
		return errors.New("Password must be at least 8 characters")
	}
	if len(password) > 72 {
		return errors.New("Password must be 72 characters or less")
	}
	return nil
}

// MaxNoteLength is the longest note allowed, in characters.
const MaxNoteLength = 500

// ValidateNote counts characters rather than bytes, so emoji and accented letters aren't penalized.
func ValidateNote(note string) error {
	if utf8.RuneCountInString(note) > MaxNoteLength {
		return fmt.Errorf("Note must be %d characters or less", MaxNoteLength)
	}
	return nil
}

func ValidateName(name string) error {
	if name == "" {
		return errors.New("Name is required")
	}
	if len([]rune(name)) > 100 {
		return errors.New("Name must be 100 characters or less")
	}
	return nil
}
