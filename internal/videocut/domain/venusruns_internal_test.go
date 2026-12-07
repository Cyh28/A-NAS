package domain

import (
	"strings"
	"testing"
)

// No more than venusRun shots in a row come from one video once a picture's
// shots are in shooting order, counting the shots before them, and a video's
// own shots keep their order (#837 review, Codex P2). An item is a video's
// letter and a shot number, so a shot played out of order shows.
func TestBreakRunsKeepsAVideoToThreeInARow(t *testing.T) {
	for _, c := range []struct{ before, items, want string }{
		{"", "A1 A2 A3 A4 B1 B2 B3 B4", "A1 A2 A3 B1 A4 B2 B3 B4"},
		{"", "A1 A2 A3 A4 A5 B1", "A1 A2 A3 B1 A4 A5"},
		{"", "A1 A2 A3 B1 B2 B3", "A1 A2 A3 B1 B2 B3"},
		{"A", "A1 A2 A3 B1", "A1 A2 B1 A3"},
		{"A A", "A1 A2 B1 B2", "A1 B1 A2 B2"},
		{"", "A1 A2 A3 A4 A5", "A1 A2 A3 A4 A5"},
		{"B B B", "B1 C1 A1", "C1 B1 A1"},
	} {
		items := strings.Fields(c.items)
		breakRuns(items, strings.Fields(c.before), func(s string) string { return s[:1] })
		if got := strings.Join(items, " "); got != c.want {
			t.Errorf("after %q: %q became %q, want %q", c.before, c.items, got, c.want)
		}
	}
}
