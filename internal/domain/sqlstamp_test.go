package domain

import "testing"

// The audit log and the credit ledger store real instants in UTC. Brisbane
// is +10 with no daylight saving, so anything recorded between midnight and
// 10am local carries the previous day's UTC date. Reading the date straight
// off the stored string reported those as happening yesterday.
func TestAUTCStampIsShownAsTheLocalDay(t *testing.T) {
	const bris = "Australia/Brisbane"

	cases := []struct {
		name, stamp, want string
	}{
		{
			// The case seen on screen: a booking taken at 03:56 on the 12th
			// Brisbane time was logged as 17:56 on the 11th UTC, and the
			// activity page called it Friday the 11th.
			name:  "early morning crosses the date line",
			stamp: "2026-12-11 17:56:58",
			want:  "2026-12-12T03:56",
		},
		{
			name:  "the afternoon stays on the same day",
			stamp: "2026-12-12 01:30:00",
			want:  "2026-12-12T11:30",
		},
		{
			name:  "exactly the boundary",
			stamp: "2026-12-11 14:00:00",
			want:  "2026-12-12T00:00",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FromSQLStamp(c.stamp, bris); got != c.want {
				t.Errorf("FromSQLStamp(%q) = %q, want %q", c.stamp, got, c.want)
			}
		})
	}
}

// Something unparseable is handed back as it came rather than turned into
// a confident wrong date.
func TestAnUnreadableStampIsLeftAlone(t *testing.T) {
	for _, s := range []string{"", "not a time", "2026-13-45"} {
		if got := FromSQLStamp(s, "Australia/Brisbane"); got != s {
			t.Errorf("FromSQLStamp(%q) = %q, want it unchanged", s, got)
		}
	}
}
