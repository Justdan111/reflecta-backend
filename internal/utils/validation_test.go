package utils

import (
	"strings"
	"testing"
)

func TestValidateNoteCountsCharactersNotBytes(t *testing.T) {
	if err := ValidateNote(strings.Repeat("😊", 500)); err != nil {
		t.Errorf("500 emoji rejected: %v", err)
	}
	if err := ValidateNote(strings.Repeat("a", 501)); err == nil {
		t.Error("501 characters accepted")
	}
}
