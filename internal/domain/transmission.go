package domain

import "strings"

// An instructor's transmissions are stored as a comma-separated list on
// the instructors row, with NULL/empty meaning "no restriction".
//
// Empty is deliberately permissive. Every row that existed before this
// feature is empty, and so is every row in a clone that does not teach
// driving. Treating empty as "teaches nothing" would empty the booking
// calendar for every one of them on the day this shipped.

// ParseTransmissions reads the stored list. Empty gives nil, meaning no
// restriction rather than no ability.
func ParseTransmissions(stored string) []string {
	var out []string
	for _, part := range strings.Split(stored, ",") {
		if v := strings.TrimSpace(strings.ToLower(part)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// JoinTransmissions renders a list for storage, normalised and
// deduplicated so the column holds one spelling of each value.
func JoinTransmissions(values []string) string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(strings.ToLower(v))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return strings.Join(out, ",")
}

// TeachesTransmission reports whether an instructor whose stored list is
// `stored` can take a lesson in `want`.
//
// Both empties mean yes: an instructor with no list set has not been
// restricted, and a request with no transmission did not ask for one.
func TeachesTransmission(stored, want string) bool {
	want = strings.TrimSpace(strings.ToLower(want))
	if want == "" {
		return true
	}
	teaches := ParseTransmissions(stored)
	if len(teaches) == 0 {
		return true
	}
	for _, t := range teaches {
		if t == want {
			return true
		}
	}
	return false
}
