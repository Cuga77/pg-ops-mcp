package postgres

import (
	"strings"
	"testing"
	"time"
)

func TestInvalidTimeoutBeforeDial(t *testing.T) {
	for _, d := range []time.Duration{0, time.Microsecond, 2147483648 * time.Millisecond} {
		c, err := NewClient(t.Context(), "postgres://reader@localhost/db", d)
		if c != nil || err == nil || !strings.Contains(err.Error(), "timeout outside") {
			t.Fatalf("accepted timeout %v: %v", d, err)
		}
	}
}
