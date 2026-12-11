package calendar

import (
	"errors"
	"testing"
)

// The forms a resolver may expand to loopback or a private range. Each one
// reached the dialer before parseIPLoose existed, and whether it connected
// depended on the host's resolver rather than on any decision of ours.
func TestShorthandLiteralsAreRefused(t *testing.T) {
	for _, raw := range []string{
		"http://127.1/cal.ics",               // two parts
		"http://127.0.1/cal.ics",             // three parts
		"http://2130706433/cal.ics",          // decimal
		"http://0x7f000001/cal.ics",          // hex
		"http://0177.0.0.1/cal.ics",          // octal
		"http://0x7f.1/cal.ics",              // mixed
		"http://127.0.0.1./cal.ics",          // trailing dot
		"http://192.168.257/cal.ics",         // last part absorbs two bytes
		"http://2852039166/cal.ics",          // decimal 169.254.169.254
		"http://0251.0376.0251.0376/cal.ics", // octal metadata address
		"http://3232235777/cal.ics",          // decimal 192.168.1.1
		"http://0/cal.ics",                   // 0.0.0.0
	} {
		if _, err := NormaliseURL(raw); !errors.Is(err, ErrPrivateHost) {
			t.Errorf("%q gave %v, want ErrPrivateHost", raw, err)
		}
	}
}

// The parser must not swallow real hostnames or public literals.
func TestParseIPLooseLeavesRealHostsAlone(t *testing.T) {
	for _, host := range []string{
		"calendar.google.com",
		"example.com",
		"p31-caldav.icloud.com",
		"a.b.c.d",
		"127.0.0.1.5", // five parts is not a literal
		"999.1",       // first component out of range
		"127.0.0.256", // last component out of range
		"0x",          // not a number
		"",
		"outlook.office365.com",
	} {
		if ip := parseIPLoose(host); ip != nil {
			t.Errorf("parseIPLoose(%q) = %v, want nil", host, ip)
		}
	}
}

func TestPublicLiteralsStillPass(t *testing.T) {
	for _, host := range []string{"8.8.8.8", "1.1.1.1", "134744072"} {
		ip := parseIPLoose(host)
		if ip == nil {
			t.Fatalf("parseIPLoose(%q) = nil, want an address", host)
		}
		if isPrivate(ip) {
			t.Errorf("%q (%v) treated as private", host, ip)
		}
	}
}

func TestShorthandExpandsTheWayAResolverWould(t *testing.T) {
	for _, c := range []struct{ host, want string }{
		{"127.1", "127.0.0.1"},
		{"127.0.1", "127.0.0.1"},
		{"2130706433", "127.0.0.1"},
		{"0x7f000001", "127.0.0.1"},
		{"0177.0.0.1", "127.0.0.1"},
		{"2852039166", "169.254.169.254"},
		{"192.168.257", "192.168.1.1"},
		{"10.0.0.5", "10.0.0.5"},
	} {
		got := parseIPLoose(c.host)
		if got == nil || got.String() != c.want {
			t.Errorf("parseIPLoose(%q) = %v, want %s", c.host, got, c.want)
		}
	}
}
