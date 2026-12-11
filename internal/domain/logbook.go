package domain

// Queensland credits an hour with an accredited instructor as three hours
// in a learner's logbook, up to ten instructor hours — thirty logbook
// hours, out of the hundred a learner needs.
//
// Every school in Brisbane advertises the rule. None of them tell a
// learner where they are against it, so people count it on paper and get
// it wrong, or stop booking at eight hours because they have lost track
// of the two still going spare.
//
// The arithmetic lives here, away from any route, because it is the kind
// of thing that gets quietly reimplemented with a different rounding rule
// in the second place it is needed.

// LogbookRule is one jurisdiction's concession. A zero Multiplier
// switches the whole feature off, which is what every clone that does
// not teach driving wants.
type LogbookRule struct {
	// Logbook hours granted per hour taught.
	Multiplier float64
	// Most instructor hours that attract the concession. Zero means no
	// cap.
	MaxInstructorHours float64
	// Total hours the learner needs, for context. Zero hides it.
	TotalRequired float64
}

// Off reports whether this school tracks logbook hours at all.
func (r LogbookRule) Off() bool { return r.Multiplier <= 0 }

// LogbookProgress is where a learner stands.
type LogbookProgress struct {
	// Hours actually taught, counting every completed lesson.
	TaughtHours float64
	// Of those, the hours that earned the concession — capped.
	CountedHours float64
	// Instructor hours still eligible. Zero once the cap is reached.
	RemainingHours float64
	// Logbook hours earned: CountedHours × Multiplier.
	LogbookHours float64
	// The most this concession can ever be worth.
	MaxLogbookHours float64
	// True once no further lesson earns the concession.
	CapReached bool
}

// Logbook works out a learner's position from the minutes they have been
// taught.
//
// Hours beyond the cap are still reported as taught — the lessons
// happened, and showing someone fewer hours than they sat through reads
// as a mistake — but they stop adding to the logbook total, which is
// what the rule actually says.
func Logbook(rule LogbookRule, taughtMinutes int) LogbookProgress {
	if rule.Off() {
		return LogbookProgress{}
	}

	taught := round2(float64(taughtMinutes) / 60)
	counted := taught
	if rule.MaxInstructorHours > 0 && counted > rule.MaxInstructorHours {
		counted = rule.MaxInstructorHours
	}

	p := LogbookProgress{
		TaughtHours:  taught,
		CountedHours: counted,
		LogbookHours: round2(counted * rule.Multiplier),
	}
	if rule.MaxInstructorHours > 0 {
		p.RemainingHours = round2(rule.MaxInstructorHours - counted)
		p.MaxLogbookHours = round2(rule.MaxInstructorHours * rule.Multiplier)
		p.CapReached = p.RemainingHours <= 0
	}
	return p
}
