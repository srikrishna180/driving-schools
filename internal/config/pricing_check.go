package config

import "sort"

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
