// Package directory answers one question: which driving school's server
// does this email address belong to?
//
// The app is one App Store listing, but every school runs its own
// deployment, so a build cannot ship a server address baked in. The first
// version of the app asked the instructor to type a URL, which is both a
// thing no instructor knows and the kind of screen an App Review engineer
// reads as unfinished software.
//
// Matching is by email domain, with exact addresses as an escape hatch.
// Neither reaches the common case, though: most of these schools are one
// to four people on their own gmail.com addresses, where a domain match
// would point every Gmail user in the country at one school and an exact
// list means we edit a file every time somebody is hired. So a school
// also has a short code, which the owner passes on to staff the way they
// already pass on everything else, and which the app asks for when the
// address alone finds nothing.
package directory

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// School is one deployment: a name to show, and the base URL the app
// talks to from then on.
type School struct {
	Name string `json:"name"`
	URL  string `json:"url"`

	// Domains matches every address at a domain — the normal case for a
	// school with its own mail.
	Domains []string `json:"domains,omitempty"`

	// Addresses matches one person exactly: the owner whose school has a
	// domain but who still uses a personal address, or one person at a
	// franchise that shares a domain.
	Addresses []string `json:"addresses,omitempty"`

	// Code is what somebody types when their address matches nothing —
	// the case for a school whose four instructors are all on gmail.
	// Compared with case and spaces ignored, because it is read off a
	// text message or the side of a car.
	Code string `json:"code,omitempty"`
}

type file struct {
	Schools []School `json:"schools"`
}

// Directory is the loaded list, re-read when the file on disk changes.
//
// Re-reading rather than restarting because adding a school should not
// interrupt the ones already signed in: the file is written, and the next
// lookup sees it.
type Directory struct {
	path string

	mu      sync.RWMutex
	schools []School
	modTime time.Time
	size    int64
}

// Open reads the file once so a bad path or malformed JSON is a startup
// failure, not a surprise at the first sign-in.
func Open(path string) (*Directory, error) {
	d := &Directory{path: path}
	if err := d.reload(); err != nil {
		return nil, err
	}
	return d, nil
}

// NewStatic builds a directory from values, for tests and for anyone
// embedding this without a file.
func NewStatic(schools []School) *Directory {
	return &Directory{schools: schools}
}

func (d *Directory) reload() error {
	info, err := os.Stat(d.path)
	if err != nil {
		return fmt.Errorf("directory file: %w", err)
	}

	d.mu.RLock()
	fresh := info.ModTime().Equal(d.modTime) && info.Size() == d.size
	d.mu.RUnlock()
	if fresh {
		return nil
	}

	raw, err := os.ReadFile(d.path)
	if err != nil {
		return fmt.Errorf("directory file: %w", err)
	}
	var parsed file
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("directory file %s: %w", d.path, err)
	}
	codes := map[string]string{}
	for i, s := range parsed.Schools {
		if s.Name == "" || s.URL == "" {
			return fmt.Errorf("directory file %s: school %d needs a name and a url", d.path, i)
		}
		if code := normaliseCode(s.Code); code != "" {
			if other, taken := codes[code]; taken {
				// Two schools with one code means whoever typed it gets
				// somebody else's server, which is the one outcome this
				// whole file exists to prevent.
				return fmt.Errorf("directory file %s: %s and %s share the code %q",
					d.path, other, s.Name, s.Code)
			}
			codes[code] = s.Name
		}
		if !strings.HasPrefix(s.URL, "https://") {
			// Plain http would hand the bearer token to anyone on the
			// same network. A school that has not got a certificate is
			// not ready to be in here.
			return fmt.Errorf("directory file %s: %s must be https", d.path, s.Name)
		}
	}

	d.mu.Lock()
	d.schools = parsed.Schools
	d.modTime, d.size = info.ModTime(), info.Size()
	d.mu.Unlock()
	return nil
}

// Lookup returns the school an address belongs to.
//
// An exact address wins over a domain, so one person at a school that
// shares a domain with another (a franchise, a reseller) can be pointed
// somewhere specific without moving everybody.
func (d *Directory) Lookup(email string) (School, bool) {
	if d.path != "" {
		// A failure here is not fatal: the copy already in memory is
		// still correct, and refusing every sign-in because somebody
		// saved half a JSON file would be worse than serving the last
		// good one.
		_ = d.reload()
	}

	address := normalise(email)
	if address == "" {
		return School{}, false
	}
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return School{}, false
	}
	domain := address[at+1:]

	d.mu.RLock()
	defer d.mu.RUnlock()

	for _, s := range d.schools {
		for _, a := range s.Addresses {
			if normalise(a) == address {
				return s, true
			}
		}
	}
	for _, s := range d.schools {
		for _, dom := range s.Domains {
			if strings.ToLower(strings.TrimSpace(dom)) == domain {
				return s, true
			}
		}
	}
	return School{}, false
}

// LookupCode returns the school with this code.
//
// The fallback when an address matches nothing. Codes are compared with
// case and spaces ignored: it is typed from memory or off a text message,
// and "drive 01" should not be a different school from "DRIVE01".
func (d *Directory) LookupCode(code string) (School, bool) {
	if d.path != "" {
		_ = d.reload()
	}
	want := normaliseCode(code)
	if want == "" {
		return School{}, false
	}

	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, s := range d.schools {
		if normaliseCode(s.Code) == want {
			return s, true
		}
	}
	return School{}, false
}

func normaliseCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(code) {
		// Spaces and hyphens dropped rather than rejected: somebody
		// reading "DRIVE-01" aloud is describing the same school as
		// somebody who types "drive01".
		if r == ' ' || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Count reports how many schools are loaded, for the health endpoint.
//
// It re-reads first for the same reason Lookup does: the first thing
// anybody checks after editing the file is this number, and a stale one
// reads as "the edit did not work".
func (d *Directory) Count() int {
	if d.path != "" {
		_ = d.reload()
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.schools)
}

func normalise(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
