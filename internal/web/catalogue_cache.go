package web

import (
	"log/slog"
	"sync"

	"github.com/srikrishna180/driving-schools/internal/booking"
	"github.com/srikrishna180/driving-schools/internal/catalog"
	"github.com/srikrishna180/driving-schools/internal/config"
)

// The catalogue lives in the database now, but almost every caller wants
// it the way it has always been handed to them: as fields on a
// config.School. This keeps that shape.
//
// It is cached because the booking page asks for it on every request and
// the answer changes only when an owner edits it — and because the public
// pages ask too, which means an anonymous visitor would otherwise cost two
// queries before anything is rendered. The cache is dropped whole on any
// write (catalogueChanged), rather than patched: a stale catalogue shows
// somebody a price that is not for sale, and there is no version of that
// worth the cleverness.

type catalogueCache struct {
	mu     sync.RWMutex
	loaded bool
	school config.School
}

// school is the configuration with this school's live catalogue in it.
// Every reader uses it in place of s.cfg; s.cfg remains the source for
// everything that genuinely is a deployment decision, and the seed the
// catalogue starts from.
func (s *Server) school() config.School {
	s.catalogue.mu.RLock()
	if s.catalogue.loaded {
		out := s.catalogue.school
		s.catalogue.mu.RUnlock()
		return out
	}
	s.catalogue.mu.RUnlock()

	s.catalogue.mu.Lock()
	defer s.catalogue.mu.Unlock()
	if s.catalogue.loaded {
		return s.catalogue.school
	}

	out := s.cfg
	tenantID, _, _, err := s.tenant()
	if err != nil {
		// No tenant row yet — this is a database mid-onboarding. Fall back
		// to the configured catalogue rather than showing an empty shop,
		// and do not mark the cache loaded, so the next request tries again.
		slog.Warn("catalogue: no tenant yet, using the configured catalogue", "err", err)
		return out
	}

	services, packages, err := catalog.Load(s.db, tenantID, s.cfg)
	if err != nil {
		slog.Error("catalogue: could not load, using the configured one", "err", err)
		return out
	}

	// The cancellation scale rides along in the same cache. It is read on
	// the same pages, changes as rarely, and is wanted in the same shape
	// — a second cache for three rows would only be a second thing to
	// forget to invalidate.
	tiers, err := booking.LoadTiers(s.db, tenantID, s.cfg.CancellationTiers)
	if err != nil {
		slog.Error("cancellation tiers: could not load, using the configured ones", "err", err)
		return out
	}

	// The three scheduling numbers ride along too, for the same reason
	// the tiers do: read on the same pages, changed as rarely, and a
	// second cache would only be a second thing to forget to drop.
	rules, err := booking.LoadRules(s.db, tenantID, booking.Rules{
		MinimumNoticeHours:  s.cfg.MinimumNoticeHours,
		BookingWindowDays:   s.cfg.BookingWindowDays,
		TravelBufferMinutes: s.cfg.TravelBufferMinutes,
	})
	if err != nil {
		slog.Error("booking rules: could not load, using the configured ones", "err", err)
		return out
	}
	out.MinimumNoticeHours = rules.MinimumNoticeHours
	out.BookingWindowDays = rules.BookingWindowDays
	out.TravelBufferMinutes = rules.TravelBufferMinutes

	out.Services = catalog.Plain(services)
	out.Packages = catalog.PlainPackages(packages)
	out.CancellationTiers = booking.Plain(tiers)
	s.catalogue.school = out
	s.catalogue.loaded = true
	return out
}

// catalogueChanged is called after every write. The next reader reloads.
func (s *Server) catalogueChanged() {
	s.catalogue.mu.Lock()
	s.catalogue.loaded = false
	s.catalogue.mu.Unlock()
}
