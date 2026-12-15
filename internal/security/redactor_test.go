package security

import (
	"strings"
	"testing"
)

func TestRegexRedactor_Redact(t *testing.T) {
	r := NewRegexRedactor()

	in := `SELECT * FROM users WHERE email = 'alice@example.com' AND phone = '+7-999-123-45-67' AND ts = 1734250000 AND token = 'supersecret123' AND access_token = 'acc_xyz_123' AND hdr = 'Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U' AND json = {"db_password": "my_db_password", "client_secret": "sec_val_42"} AND escaped = "{\"refresh_token\": \"ref_key_999\"}" AND auth = {"authorization": "Basic dXNlcjpwYXNz"}`
	out := r.Redact(in)

	checks := []string{
		"alice@example.com",
		"+7-999-123-45-67",
		"supersecret123",
		"acc_xyz_123",
		"my_db_password",
		"sec_val_42",
		"ref_key_999",
		"Basic dXNlcjpwYXNz",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
	}
	for _, secret := range checks {
		if strings.Contains(out, secret) {
			t.Errorf("expected %q to be redacted in %q", secret, out)
		}
	}
	// Unix timestamp must NOT be redacted as a phone number
	if !strings.Contains(out, "1734250000") {
		t.Errorf("expected unix timestamp 1734250000 to remain intact in %q", out)
	}
}
