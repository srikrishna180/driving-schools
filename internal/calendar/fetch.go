package calendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Importing a staff member's own calendar so its events block availability.
//
// THE SERVER FETCHES A URL A USER TYPED. That makes this an SSRF primitive
// unless the destination is checked: "http://169.254.169.254/..." would have
// the server read its own cloud credentials and paste them into an error
// message. The guard below is not optional and must not be loosened.

const (
	// maxFeedBytes bounds the download. A feed is tens of kilobytes; this
	// stops a hostile URL streaming gigabytes into memory.
	maxFeedBytes = 5 << 20 // 5MB

	// fetchTimeout bounds the whole request, including redirects. A URL
	// that accepts the connection and then trickles bytes would otherwise
	// hold a goroutine indefinitely.
	fetchTimeout = 15 * time.Second

	// maxRedirects — a feed that bounces more than this is either broken
	// or trying to walk somewhere private via a redirect chain.
	maxRedirects = 3
)

var (
	ErrBadScheme   = errors.New("that address must start with http:// or https://")
	ErrPrivateHost = errors.New("that address points somewhere private, so it can't be used")
	// Separate from ErrPrivateHost on purpose: somebody who mistyped a
	// domain should be told it does not exist, not accused of pointing at
	// something internal.
	ErrUnreachable = errors.New("we couldn't find that address")
	ErrTooBig      = errors.New("that calendar is too large to import")
)

// NormaliseURL checks a user-supplied feed address and returns it cleaned.
//
// webcal:// is what Apple hands people when they copy a calendar address,
// so it is accepted and rewritten rather than rejected — refusing it makes
// the feature look broken for the people most likely to use it.
func NormaliseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if after, found := strings.CutPrefix(raw, "webcal://"); found {
		raw = "https://" + after
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrBadScheme
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		// file://, gopher://, ftp:// — every one of them is somebody
		// trying to read something that is not a calendar.
		return "", ErrBadScheme
	}
	if u.Host == "" {
		return "", ErrBadScheme
	}

	if err := checkHost(u.Hostname()); err != nil {
		return "", err
	}
	return u.String(), nil
}

// checkHost refuses anything that resolves to an address the server can
// reach but the internet cannot.
//
// Resolution happens here AND again on every redirect, because a hostile
// host can answer with a public address once and a private one a moment
// later — the DNS rebinding attack. The dialer check below is what actually
// closes that window; this one gives a clear error before any connection.
func checkHost(host string) error {
	if host == "" {
		return ErrPrivateHost
	}

	// An IP literal is judged on its own, never by asking a resolver: the
	// shorthand forms (127.1, 2130706433, 0x7f000001) are expanded by some
	// resolvers and rejected by others, so DNS is not a sound place to
	// decide this. See parseIPLoose.
	if ip := parseIPLoose(host); ip != nil {
		if isPrivate(ip) {
			return ErrPrivateHost
		}
		return nil
	}

	ips, err := net.LookupIP(host)
	if err != nil {
		return ErrUnreachable
	}
	if len(ips) == 0 {
		return ErrUnreachable
	}
	for _, ip := range ips {
		if isPrivate(ip) {
			return ErrPrivateHost
		}
	}
	return nil
}

// isPrivate covers every range that is not the public internet.
func isPrivate(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}

	// 169.254.169.254 is link-local and already covered, but it is the one
	// that matters most — AWS, GCP and Azure all serve instance
	// credentials there — so it is named explicitly to stop anybody
	// "simplifying" the check above.
	if ip.Equal(net.IPv4(169, 254, 169, 254)) {
		return true
	}

	// Carrier-grade NAT (100.64.0.0/10): not private by Go's definition,
	// but not publicly routable either, and it is where a lot of internal
	// infrastructure lives.
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true
	}

	// IPv6-mapped IPv4 would otherwise slip past the checks above.
	if v4 := ip.To4(); v4 != nil && !ip.Equal(v4) {
		return isPrivate(v4)
	}
	return false
}

// safeClient builds an HTTP client that re-checks every address it dials.
//
// The URL check alone is not enough: between resolving and connecting, a
// hostile DNS server can change its answer. Checking inside the dialer is
// the only place the decision and the connection are the same event.
func safeClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}

	return &http.Client{
		Timeout: fetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			// A redirect is a fresh destination and gets the same scrutiny.
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return ErrBadScheme
			}
			return checkHost(req.URL.Hostname())
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				// parseIPLoose, not net.ParseIP: addr still holds whatever
				// the URL said, so a shorthand literal would otherwise be
				// handed straight to the resolver.
				if ip := parseIPLoose(host); ip != nil && isPrivate(ip) {
					return nil, ErrPrivateHost
				}
				return dialer.DialContext(ctx, network, addr)
			},
			// No connection reuse across feeds: a pooled connection to a
			// host that was public a minute ago sidesteps the dial check.
			DisableKeepAlives: true,
		},
	}
}

// Fetch downloads a calendar feed.
//
// Always uses the guarded client. Tests that need to reach a local server
// go through fetchWith, which keeps the guard in one place rather than
// adding an "allow private" flag that could be set in production.
func Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	clean, err := NormaliseURL(rawURL)
	if err != nil {
		return nil, err
	}
	return fetchWith(ctx, safeClient(), clean)
}

// fetchWith performs the download itself: size cap, status check, read.
func fetchWith(ctx context.Context, client *http.Client, clean string) ([]byte, error) {

	req, err := http.NewRequestWithContext(ctx, "GET", clean, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/calendar, text/plain")

	res, err := client.Do(req)
	if err != nil {
		// Unwrapped so the caller can tell a blocked destination from a
		// calendar that is merely down.
		if errors.Is(err, ErrPrivateHost) || errors.Is(err, ErrBadScheme) {
			return nil, errors.Unwrap(err)
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			if errors.Is(urlErr.Err, ErrPrivateHost) {
				return nil, ErrPrivateHost
			}
			if errors.Is(urlErr.Err, ErrBadScheme) {
				return nil, ErrBadScheme
			}
		}
		return nil, fmt.Errorf("couldn't reach that calendar")
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("that calendar answered with %d", res.StatusCode)
	}

	// LimitReader plus one extra byte, so an oversized feed is detected
	// rather than silently truncated into a half-parsed calendar.
	body, err := io.ReadAll(io.LimitReader(res.Body, maxFeedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("couldn't read that calendar")
	}
	if len(body) > maxFeedBytes {
		return nil, ErrTooBig
	}
	return body, nil
}
