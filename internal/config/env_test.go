package config

import (
	"strings"
	"testing"
)

func TestValidateJWTSecretRejectsMissingOrShortSecrets(t *testing.T) {
	for name, secret := range map[string]string{"empty": "", "short": "too-short", "placeholder": "JWT_SECRET"} {
		if err := ValidateJWTSecret(secret); err == nil {
			t.Errorf("%s secret %q was accepted", name, secret)
		}
	}
	if err := ValidateJWTSecret(strings.Repeat("x", 32)); err != nil {
		t.Errorf("32-character secret rejected: %v", err)
	}
}

func TestPortDefaultsTo4000(t *testing.T) {
	t.Setenv("PORT", "")
	if got := Port(); got != "4000" {
		t.Fatalf("Port() = %q, want 4000", got)
	}
	t.Setenv("PORT", "8080")
	if got := Port(); got != "8080" {
		t.Fatalf("Port() = %q, want 8080", got)
	}
}
