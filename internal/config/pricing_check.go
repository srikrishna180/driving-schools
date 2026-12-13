package config

import (
	"sort"
	"strings"
)

// Instructor is just enough of one to price a lesson.
type Instructor struct {
	Name string
	Rate float64
}

// PriceAnomaly is a longer lesson that costs no more than a shorter one.
type PriceAnomaly struct {
	Instructor   string
	Shorter      string
	ShorterPrice float64
	Longer       string
	LongerPrice  float64
}

// PriceAnomalies finds lessons that are cheaper the longer they get.
//
// Two separate screens set prices and neither could see the other. A
// service with a fixed price is set on the shop page; everything else
// follows the instructor's hourly rate, set in settings. Raise the rate
// far enough and the fixed price stops being a discount: at $90 an hour
// a 1.5-hour lesson came to $135 while the two-hour stayed at its fixed
// $130, so a customer bought more for less and nobody was told.
//
// The owner did nothing wrong — they used the control the app gave them.
// That makes it the app's job to notice, which is the whole point of
// the owner not needing to ring anyone.
//
// Pure, so both screens can call it and neither can drift from the
// other.
func (s School) PriceAnomalies(staff []Instructor) []PriceAnomaly {
	// Shortest first, so "longer" always means later in the list.
	services := make([]Service, len(s.Services))
	copy(services, s.Services)
	sort.Slice(services, func(i, j int) bool {
		return services[i].Minutes < services[j].Minutes
	})

	var out []PriceAnomaly
	for _, person := range staff {
		if person.Rate <= 0 {
			continue
		}
		for i := range services {
			for j := i + 1; j < len(services); j++ {
				shorter := PriceForService(services[i], person.Rate)
				longer := PriceForService(services[j], person.Rate)
				// Equal counts: two lessons of different lengths at the
				// same price is not a discount, it is a mistake that
				// reads as one.
				if longer <= shorter {
					out = append(out, PriceAnomaly{
						Instructor:   person.Name,
						Shorter:      services[i].Name,
						ShorterPrice: shorter,
						Longer:       services[j].Name,
						LongerPrice:  longer,
					})
				}
			}
		}
	}
	return out
}

// minimumCharge is the smallest amount a card network will take, by
// currency. Below it Stripe rejects the payment outright, so a price
// under this cannot be sold at all.
//
// Stripe publishes these per currency; the ones a clone is plausibly
// deployed in are listed and everything else falls back to the common
// value. Being slightly conservative is the safe direction: warning
// about a 50c lesson that would in fact have gone through costs the
// owner nothing, where missing one costs them the booking.
var minimumCharge = map[string]float64{
	"AUD": 0.50, "USD": 0.50, "NZD": 0.50, "CAD": 0.50,
	"GBP": 0.30, "EUR": 0.50, "SGD": 0.50,
}

// MinimumCharge is the smallest price this school could actually take
// money for.
func (s School) MinimumCharge() float64 {
	if v, ok := minimumCharge[strings.ToUpper(s.Currency)]; ok {
		return v
	}
	return 0.50
}

// Unchargeable is a lesson priced at something no card can be charged.
type Unchargeable struct {
	Instructor string
	Service    string
	Price      float64
	Minimum    float64
}

// UnchargeableServices finds lessons nobody can buy.
//
// An hourly rate of zero prices every lesson at $0.00, and Stripe
// refuses to open a payment for nothing. The booking page still
// advertises the lesson and still takes the learner all the way to the
// card form before failing — so the damage is a customer who got to
// the last step and left, which looks like no event at all from the
// owner's side. Lost bookings are invisible; that is what makes this
// worth warning about rather than logging.
//
// PriceAnomalies deliberately skips a rate of zero, because "longer
// costs no more than shorter" is true but useless when both are free.
// This is the check that catches it instead, so between them no rate
// goes unexamined.
func (s School) UnchargeableServices(staff []Instructor) []Unchargeable {
	floor := s.MinimumCharge()

	var out []Unchargeable
	for _, person := range staff {
		for _, svc := range s.Services {
			price := PriceForService(svc, person.Rate)
			if price < floor {
				out = append(out, Unchargeable{
					Instructor: person.Name,
					Service:    svc.Name,
					Price:      price,
					Minimum:    floor,
				})
			}
		}
	}
	return out
}
