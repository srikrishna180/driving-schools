// Package marketing is the public website's content.
//
// It lives in Go rather than in a database because none of it changes
// without a deploy: this is the copy on the brochure, not business data. It
// lives apart from the templates so that re-theming a clone means editing
// one file of prose, not hunting through markup.
//
// The booking app and this site are one binary. That is the point: the
// package slugs here are the same values config.School.Packages declares, so
// a link from a price card to a checkout page cannot go stale the way it did
// when the two were separate repositories.
package marketing

// Testimonial is one review, as the customer wrote it.
//
// Text is reproduced verbatim, typos included — tidying a review into
// marketing voice is how a review page stops reading as real.
type Testimonial struct {
	Name   string
	Rating int
	Text   string
}

// Video is one YouTube entry. Only the id is stored: the thumbnail and watch
// URLs are derived, so there is nothing to update if YouTube changes a path.
type Video struct {
	ID          string
	Title       string
	Description string
	Category    string
}

// Thumb is the still YouTube serves for a video.
func (v Video) Thumb() string { return "https://i.ytimg.com/vi/" + v.ID + "/hqdefault.jpg" }

// Watch is the page a visitor is sent to. Deliberately youtube.com rather
// than an embed: an embed loads Google's player and its cookies on a page
// that has not asked the visitor about either.
func (v Video) Watch() string { return "https://www.youtube.com/watch?v=" + v.ID }

// Feature is one reason-to-choose-us item.
type Feature struct {
	Title string
	Body  string
}

// Service is one thing the school sells, as the website describes it. This is
// sales copy and has no bearing on what can be booked — config.School.Services
// decides that.
type Service struct {
	Title string
	Body  string
	Href  string
}

// Instructor is a member of staff as the public sees them. Kept separate from
// the instructors table on purpose: who appears on the website is an editorial
// choice, and a new hire should not appear on the home page before anyone has
// written a line about them.
type Instructor struct {
	Name string
	Kind string
}

// Hour is one day's trading hours.
type Hour struct {
	Day   string
	Hours string
}

// Site is everything the public pages render.
type Site struct {
	Name        string
	Tagline     string
	Description string
	Phone       string
	// PhoneDigits is the number with nothing but digits, for a tel: link.
	// The scheme stays a literal in the template: html/template refuses to
	// emit a tel: URL that arrives as a whole value and writes #ZgotmplZ
	// instead, which renders a dead "call us" button on every page.
	PhoneDigits string
	Email       string
	Suburb      string
	Region      string
	Postcode    string
	Country     string
	Facebook    string
	YouTube     string
	HeroVideoID string

	HeroKicker string
	HeroTitle  string
	HeroBody   string

	Features     []Feature
	Services     []Service
	Instructors  []Instructor
	Hours        []Hour
	Suburbs      []string
	Testimonials []Testimonial
	Videos       []Video
}

// Rating averages the reviews, for the schema.org block and the star line.
func (s Site) Rating() float64 {
	if len(s.Testimonials) == 0 {
		return 0
	}
	total := 0
	for _, t := range s.Testimonials {
		total += t.Rating
	}
	return float64(total) / float64(len(s.Testimonials))
}

// Reviews is how many reviews the rating is drawn from.
func (s Site) Reviews() int { return len(s.Testimonials) }

// VideoCategories lists the categories present, in a fixed order so the
// filter chips do not reshuffle between deploys.
func (s Site) VideoCategories() []string {
	order := []string{"Mock Tests", "Test Routes", "Tips & Tricks", "Student Tests", "Driving Lessons"}
	seen := map[string]bool{}
	for _, v := range s.Videos {
		seen[v.Category] = true
	}
	out := []string{}
	for _, c := range order {
		if seen[c] {
			out = append(out, c)
		}
	}
	return out
}

// VideosIn returns the videos of one category.
func (s Site) VideosIn(category string) []Video {
	out := []Video{}
	for _, v := range s.Videos {
		if v.Category == category {
			out = append(out, v)
		}
	}
	return out
}

// SuburbColumns splits the service-area list into n roughly equal columns,
// so the template does not have to do arithmetic.
func (s Site) SuburbColumns(n int) [][]string {
	if n < 1 {
		n = 1
	}
	per := (len(s.Suburbs) + n - 1) / n
	out := [][]string{}
	for i := 0; i < len(s.Suburbs); i += per {
		end := min(i+per, len(s.Suburbs))
		out = append(out, s.Suburbs[i:end])
	}
	return out
}

// DriveAcademy is this deployment's website.
var DriveAcademy = Site{
	Name:        "Drive Academy",
	Tagline:     "Accredited driving instructors in Brisbane, QLD",
	Description: "Professional manual and automatic driving lessons in Brisbane with over 20 years of combined experience. TMR accredited instructors, free pick-up and drop-off.",
	Phone:       "0402 585 553",
	PhoneDigits: "0402585553",
	Email:       "infodriveacademy@gmail.com",
	Suburb:      "Brisbane",
	Region:      "QLD",
	Postcode:    "4000",
	Country:     "AU",
	Facebook:    "https://www.facebook.com/driveacademy1/",
	YouTube:     "https://www.youtube.com/@driveacademy",
	HeroVideoID: "LeuI7mAIdik",

	HeroKicker: "Accredited driving instructors \u2022 Brisbane QLD",
	HeroTitle:  "Learn to drive with the professionals in Brisbane",
	HeroBody:   "Get professional manual and automatic driving lessons from accredited instructors, and join hundreds of satisfied customers.",

	Features: []Feature{
		{Title: "High pass rates", Body: "Our students learn and develop the core skills needed to pass their driving test, helping them pass with confidence."},
		{Title: "20+ years' experience", Body: "Our qualified instructors have over 20 years of professional driving training experience between them."},
		{Title: "Test-day support", Body: "Special packages to support you on your test day, including a warm-up lesson and car hire."},
		{Title: "Safety focused", Body: "We teach the latest safe-driving techniques in every lesson and prepare learners for real-world conditions."},
	},

	// Every href here is a page this binary serves. The old site linked to
	// /services/mock-tests and /services, neither of which existed.
	Services: []Service{
		{Title: "Driving lessons", Body: "Learn from professional, supportive instructors with lessons tailored to you.", Href: "/lessons"},
		{Title: "Test day package", Body: "Support on the big day: a warm-up lesson, pick-up, and car hire for your test.", Href: "/packages/automatic-test-day-package"},
		{Title: "Mock tests", Body: "Prepare with realistic mock assessments so you know exactly what to expect.", Href: "/videos"},
	},

	Instructors: []Instructor{
		{Name: "Anum", Kind: "Automatic"},
		{Name: "Ali", Kind: "Manual & automatic"},
		{Name: "Umar", Kind: "Automatic"},
		{Name: "Tas", Kind: "Automatic"},
		{Name: "Farooq", Kind: "Manual & automatic"},
	},

	Hours: []Hour{
		{Day: "Monday", Hours: "7:00am to 4:00pm"},
		{Day: "Tuesday", Hours: "7:00am to 4:00pm"},
		{Day: "Wednesday", Hours: "7:00am to 4:00pm"},
		{Day: "Thursday", Hours: "7:00am to 4:00pm"},
		{Day: "Friday", Hours: "7:00am to 4:00pm"},
		{Day: "Saturday", Hours: "7:00am to 4:00pm"},
		{Day: "Sunday", Hours: "7:00am to 4:00pm"},
	},

	Suburbs: []string{
		"Acacia Ridge", "Algester", "Annerley", "Archerfield",
		"Beenleigh", "Bethania", "Browns Plains", "Calamvale",
		"Camp Hill", "Cannon Hill", "Carbrook", "Carindale",
		"Chambers Flat", "Chelmer", "Coopers Plains", "Coorparoo",
		"Corinda", "Crestmead", "Daisy Hill", "Darra",
		"Doolandella", "Drewvale", "Durack", "Dutton Park",
		"Eight Mile Plains", "East Brisbane", "Eden's Landing", "Forest Lake",
		"Fortitude Valley", "Greenslopes", "Greenbank", "Heritage Park",
		"Hillcrest", "Holland Park", "Holland Park West", "Inala",
		"Indooroopilly", "Kangaroo Point", "Kingston", "Kuraby",
		"Logan Central", "Logan Reserve", "Logan Village", "Loganholme",
		"Loganlea", "Mackenzie", "Mansfield", "Meadowbrook",
		"Moorooka", "Mount Gravatt", "Mount Gravatt East", "New Farm",
		"Newstead", "Pallara", "Park Ridge", "Parkinson",
		"Regents Park", "Rochedale", "Rochedale South", "Runcorn",
		"Salisbury", "Slacks Creek", "Springwood", "Stones Corner",
		"Stretton", "Sunnybank", "Sunnybank Hills", "Tanah Merah",
		"Tarragindi", "Tennyson",
	},

	Testimonials: []Testimonial{
		{Name: "Lucie G", Rating: 5,
			Text: "My son had his first lesson. Very happy with everything. Highly recommend."},
		{Name: "Evan W", Rating: 5,
			Text: "Hi, Just wanted to let you know both of the kids thoroughly enjoyed their lessons on monday and it was entirely due to your personality and patience"},
		{Name: "Rachel G", Rating: 5,
			Text: "Hi Farooq, Rachel Here, Just letting ya know I Passed yay yay yay!! Thank-you Very much for the lessons. Truely appreciate it, have a wonderful, Blessed Day."},
		{Name: "Nahidur R", Rating: 5,
			Text: "They teach very effectively the road rules from all aspect - what to do, why to do and how to act with the rules, during driving on Queensland roads. I wish all the best for Drive Academy and highly recommended."},
		{Name: "Najmim F", Rating: 5,
			Text: "Tasneem is really a good instructor. she helped me a lot to get the license quickly. she is friendly. I enjoyed her accompany during lesson.I wish her all the best success in life."},
		{Name: "Majid M", Rating: 5,
			Text: "Thanks to the Drive Academy professional team, my son just passed the test in his first driving test"},
		{Name: "Rawan A", Rating: 5,
			Text: "I had my first lesson today and I really enjoyed it, My driver was very patient with me and taught me simpler ways of doing things when driving. I will definitely take more lessons and I recommend Drive academy for everyone, it really is the best!"},
		{Name: "Zara S", Rating: 5,
			Text: "I had my first lesson today and my driver was very patient and reliable. I am a lot more confident on the road and will definitely be taking more lessons. 100% recommend Drive Academy."},
		{Name: "Ali H", Rating: 5,
			Text: "Ver well trained staff. Really helpful to pass driving test."},
		{Name: "Muhammad A", Rating: 5,
			Text: "Umar was very helpful, flexible, friendly, and provided excellent tips at every step of the process. Helped me pass my test on the first attempt. Would definitely recommend this to anyone looking for driving lessons"},
		{Name: "Paramjeet K", Rating: 5,
			Text: "My first time with Drive Academy, I took lessons with Mr. Farooq and I'm thankful because I've passed today. I took their driving lessons and pre test packages, definitely worthwhile. Farooq is fatherly and always kind to help me get better. I was always given constructive feedbacks to improve. He kept making me practice whenever there was a need until he is happy with my driving and knows I have built confidence as well, his patience and great approach is highly commendable! I found Drive Academy after some research and was impressed with the videos they posted, hence called and booked my lessons. Whoever is wanting to pass don't wait, book your lessons today as they are highly skilled instructors and insya Allah you will pass. Thanks so much Mr Farooq."},
		{Name: "Amiel D", Rating: 5,
			Text: "I had my lessons with Anum, and she was very good and nice! I learned a lot from her and now i passed the test and Im very thankful!"},
		{Name: "Amina M", Rating: 5,
			Text: "The driving instructors were incredibly supportive, knowledgeable and patient with me. Ali instilled confidence in me from the very first lesson. Took me through the routes I was assessed on and provided a simplified approach for me along the way. They went the extra mile to make sure I was comfortable and confident in my driving ability and for the test."},
		{Name: "Farha A", Rating: 5,
			Text: "Excellent!! Highly recommend...got my licence on first attempt..friendly staffs and always on time"},
		{Name: "Silvie", Rating: 5,
			Text: "I had a driving lesson from Ali Khan. He was on time and in good communication by email. Ali was calm, mature, and gave me some good tips about driving in Australia(I am frome Europe). I had a perfect hour in his car and feel more and more safe to drive. He made me feel relaxed and have a positive attitude."},
		{Name: "Amber I", Rating: 5,
			Text: "I've had two lessons now and have really enjoyed my time with Tas. She is very patient and understands that we are still learning! Very good value for money. I can't wait to do more lessons with Drive Academy."},
		{Name: "Beverley C", Rating: 5,
			Text: "The staff are very supportive and professional at all times. Ali is a kind, patient, and very knowledgeable capable instructor."},
		{Name: "Monika S", Rating: 5,
			Text: "Drive academy instructors are very very patient. My instructor today was great, taught me the basics and answered any questions I had. Made sure I was fully comfortable behind the wheel"},
		{Name: "Ruri", Rating: 5,
			Text: "I had driving lessons with Ali and he has shown to be very knowledgeable and professional. I am very happy with Drive Academy and I continue to feel more and more confident whilst driving!"},
		{Name: "Sharni P", Rating: 5,
			Text: "I’ve been putting off driving lessons for years now, but had I known there were instructors out there like Anum, I would have had my licence a long time ago. Anum is knowledgeable and I feel like I’m learning a lot ... but more than that, she is patient and extremely compassionate and because of this, my confidence, which has been sorely lacking, is growing with each lesson: I’m so grateful to her and Drive Academy and look forward to my weekly drives with her."},
	},

	Videos: []Video{
		{
			ID:          "L_RII38AS7A",
			Title:       "Full Ipswich Mock Test – Real Learner. Real Pressure. Full Drive!",
			Description: "Complete mock driving test filmed in Ipswich with a real learner driver. Unedited drive showing real pressure, instructor feedback, and common hazards on actual test routes.",
			Category:    "Mock Tests",
		},
		{
			ID:          "IjGdReQnZrs",
			Title:       "How To Pass The Hazard Perception Test In 2025 - Driving Instructors Perspective!",
			Description: "Updated 2025 hazard perception test attempted by our driving instructor. Practice test with detailed explanations and tips for passing your HPT.",
			Category:    "Tips & Tricks",
		},
		{
			ID:          "DFM726EmPY0",
			Title:       "How To Pass Your Driving Test With EASE! - Logan Mock Driving Test",
			Description: "Full Logan mock test showing excellent driving habits and fundamentals. Watch and learn proper scanning, speed management, lane positioning, and steering control.",
			Category:    "Mock Tests",
		},
		{
			ID:          "3DNpaw-9YE0",
			Title:       "Brisbane Driving Test Route #4",
			Description: "Complete driving test route in Brisbane with commentary. Learn the streets, intersections, and common challenges in this test area.",
			Category:    "Test Routes",
		},
		{
			ID:          "NPlwFiS7Rgs",
			Title:       "Student Almost Crashes...TWICE - Logan Mock Test",
			Description: "Real mock test showing how to handle near-miss situations and recover from mistakes. Essential viewing for learners preparing for their test at Logan.",
			Category:    "Student Tests",
		},
		{
			ID:          "kArrTV7LCo0",
			Title:       "Common Driving Test Mistakes Students Make",
			Description: "Learn the most common errors that cause test failures and how to avoid them. Expert breakdown of mistakes at intersections, roundabouts, and more.",
			Category:    "Tips & Tricks",
		},
		{
			ID:          "-JV1yqEkqR4",
			Title:       "How To Master Roundabouts - Queensland Driving Test",
			Description: "Complete guide to navigating roundabouts correctly. Lane selection, signaling, give way rules, and multi-lane roundabout techniques.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "MNJss8Raaws",
			Title:       "Parallel Parking Made Easy - Step by Step Guide",
			Description: "Master parallel parking with this detailed step-by-step tutorial. Reference points, steering techniques, and common mistakes to avoid.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "txY-K3eZh0A",
			Title:       "Three Point Turn Tutorial - Perfect Every Time",
			Description: "Learn how to execute a perfect three-point turn for your driving test. Proper checking procedures, steering control, and positioning.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "_pGpQtMFsFg",
			Title:       "Railway Crossing Safety - What You MUST Know",
			Description: "Essential railway crossing procedures for your driving test. When to stop, how to check, and dealing with lights and boom gates.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "GdPx4Xm3Hrg",
			Title:       "Logan Test Centre Complete Guide",
			Description: "Everything you need to know about testing at Logan. Test routes, common fail points, parking areas, and local traffic conditions.",
			Category:    "Test Routes",
		},
		{
			ID:          "Ikml20AGdW4",
			Title:       "You Have To Watch This Logan Test Centre Update Before Your Test",
			Description: "Important updates about Logan Test Centre that every learner needs to know before taking their driving test. Recent changes and new procedures.",
			Category:    "Tips & Tricks",
		},
		{
			ID:          "zFAT5Fi3PPo",
			Title:       "Reverse Parking Masterclass - QLD Driving Test",
			Description: "Complete reverse parking tutorial for Queensland driving tests. Reference points, mirror use, and achieving perfect positioning.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "EKyoE9a3mKI",
			Title:       "Lane Changing & Merging - Do It Right Every Time",
			Description: "Master safe lane changes and merging for your test. Mirror checks, blind spots, signaling, and gap selection explained.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "dKU0WooWxcY",
			Title:       "Ipswich Test Centre - Complete Area Overview",
			Description: "Comprehensive guide to Ipswich test routes and common testing areas. Know the streets, roundabouts, and tricky intersections.",
			Category:    "Test Routes",
		},
		{
			ID:          "LeuI7mAIdik",
			Title:       "U-Turn Techniques - Test Day Success",
			Description: "Perfect your U-turn maneuver for test day. Proper observations, positioning, and executing safe U-turns at intersections and driveways.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "d-kqFFWsxgw",
			Title:       "She Failed Miserably...But PASSED! Don't Do These Errors",
			Description: "Learn from common driving test mistakes and see how to recover from errors during your practical assessment. Real student experience.",
			Category:    "Student Tests",
		},
		{
			ID:          "qghmGkjXnIc",
			Title:       "Observation & Checking - The Secret To Passing",
			Description: "Master the art of proper observations and checking procedures. Head checks, mirror use, and scanning techniques examiners look for.",
			Category:    "Tips & Tricks",
		},
		{
			ID:          "a_BLnnseoeA",
			Title:       "Test Day Nerves - How To Stay Calm & Confident",
			Description: "Mental preparation tips for test day success. Managing anxiety, staying focused, and performing your best under pressure.",
			Category:    "Tips & Tricks",
		},
		{
			ID:          "DIQdXgTkTrA",
			Title:       "Speed Management & Road Signs Guide",
			Description: "Understanding speed limits, speed zones, and reading road signs correctly. Essential knowledge for safe driving and passing your test.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "w7c4syn2PIk",
			Title:       "Brisbane City Driving - Advanced Test Routes",
			Description: "Navigate Brisbane CBD test routes with confidence. Multi-lane roads, tram lanes, bike lanes, and busy intersections explained.",
			Category:    "Test Routes",
		},
		{
			ID:          "2znBkAgL6EY",
			Title:       "Kerb-Side Stop & Hill Start Tutorial",
			Description: "Perfect kerb-side stopping technique and hill start procedures. Distance from curb, parking brake use, and smooth takeoffs.",
			Category:    "Driving Lessons",
		},
		{
			ID:          "bSKILmqKB2g",
			Title:       "Real Student Test - Full Commentary Drive",
			Description: "Watch a complete real student driving test with full instructor commentary. See what examiners are looking for and common pitfalls.",
			Category:    "Student Tests",
		},
		{
			ID:          "48-F7Db5XJ4",
			Title:       "Traffic Light Procedures - Green, Yellow, Red Rules",
			Description: "Master traffic light navigation for your test. When to go, when to stop, yellow light decision-making, and filter arrows.",
			Category:    "Driving Lessons",
		},
	},
}

// HeroImage is the still behind the home page headline.
//
// A local file, not the third-party video the React site autoplayed: that
// streamed several megabytes from coverr.co before the page was usable,
// over phone data, for decoration. Its declared fallback image did not
// exist, so a visitor who blocked the video got nothing.
func (s Site) HeroImage() string { return "/static/images/licence-success.jpg" }

// LessonImage illustrates the lessons page.
func (s Site) LessonImage() string { return "/static/images/lesson-car.jpg" }
