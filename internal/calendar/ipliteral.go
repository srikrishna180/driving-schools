package calendar

import (
	"math/big"
	"net"
	"strings"
)

// parseIPLoose parses the IPv4 forms that the C library's inet_aton accepts
// but net.ParseIP rejects: fewer than four parts, and octal or hexadecimal
// components. "127.1", "2130706433", "0x7f.1" and "0177.0.0.1" all mean
// 127.0.0.1 to a resolver, and all of them used to walk straight past the
// guard — net.ParseIP returns nil, so the check fell through to DNS and the
// answer depended on whose resolver was asked. On a machine whose resolver
// expands them (macOS does) that was a live SSRF hole; on one that doesn't,
// the same URL merely gave a confusing "couldn't find that address".
//
// A security control must not depend on the host's resolver, so the shorthand
// is canonicalised here and checked like any other literal.
//
// Returns nil when the host is not an IPv4 literal in any of these forms,
// which includes every real hostname.
func parseIPLoose(host string) net.IP {
	if ip := net.ParseIP(host); ip != nil {
		return ip
	}
	// A trailing dot is legal in a hostname and not part of a literal.
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return nil
	}

	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return nil
	}

	vals := make([]uint64, 0, 4)
	for _, p := range parts {
		v, ok := parseComponent(p)
		if !ok {
			return nil
		}
		vals = append(vals, v)
	}

	// Every component but the last holds exactly one byte; the last absorbs
	// whatever is left, so 127.1 is 127.0.0.1 and not 127.0.0.0 + 1.
	var total uint64
	last := len(vals) - 1
	for i, v := range vals {
		if i == last {
			limit := uint64(1) << (8 * (4 - uint(last)))
			if v >= limit {
				return nil
			}
			total |= v
			break
		}
		if v > 0xff {
			return nil
		}
		total |= v << (8 * (3 - uint(i)))
	}

	return net.IPv4(
		byte(total>>24), byte(total>>16), byte(total>>8), byte(total),
	)
}

// parseComponent reads one component with C's base rules: 0x is hex, a
// leading 0 is octal, anything else decimal.
func parseComponent(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	base := 10
	digits := s
	switch {
	case len(s) > 2 && (strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X")):
		base, digits = 16, s[2:]
	case len(s) > 1 && s[0] == '0':
		base, digits = 8, s[1:]
	}
	n, ok := new(big.Int).SetString(digits, base)
	if !ok || n.Sign() < 0 || !n.IsUint64() {
		return 0, false
	}
	v := n.Uint64()
	if v > 0xffffffff {
		return 0, false
	}
	return v, true
}
