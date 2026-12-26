package utils

import "testing"

// Revocation is by token, so two sessions must never share one. Without a unique ID,
// logging out and back in within the same second reissued the token just revoked.
func TestEveryTokenIsUniqueEvenWithinTheSameSecond(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-test-secret-test-secret")
	a, err := GenerateToken("user-1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateToken("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two logins in a row got the same token, so logging out also kills the next session")
	}
}
