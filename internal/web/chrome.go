package web

import "net/http"

// The signed-in navigation.
//
// Built on the server from who is asking, so the sidebar and the tab bar are
// one list defined once. Staff and customers get different entries and the
// same chrome — a learner should feel like they are in the same product, not
// an annex.

type navItem struct {
	Label  string
	Href   string
	Icon   string
	Active bool
}

// chromeData wraps a page in the signed-in shell.
type chromeData struct {
	SchoolName string
	WhoAmI     string
	// NavItems is every destination, which is what the sidebar shows.
	NavItems []navItem
	// Primary and Overflow split that list for the phone tab bar.
	Primary  []navItem
	Overflow []navItem
	Inner    pageData

	// Analytics, on the customer's side of the product only.
	//
	// Staff pages are an internal tool: measuring how an instructor
	// moves around their own schedule answers nothing about the
	// business and means tracking employees all day. Empty for staff,
	// so the tags are never written into their pages.
	Tracking        Tracking
	Consented       bool
	ConsentAnswered bool
	Path            string
}

// tabBarMax is how many destinations go in the phone tab bar.
//
// Four, plus a "More" tab. An owner has seven, and seven across 375px is
// 53px each — under the 44px minimum once padding is taken off, with labels
// that truncate. The rest move into a sheet rather than being squeezed.
const tabBarMax = 4

// splitForTabBar keeps the first few destinations on the bar and moves the
// rest behind "More". If the active page is one of the overflow entries it
// is pulled forward, so the bar always shows where you are — a tab bar that
// highlights nothing on the page you are looking at reads as broken.
func splitForTabBar(items []navItem) (primary, overflow []navItem) {
	if len(items) <= tabBarMax+1 {
		return items, nil
	}

	primary = append(primary, items[:tabBarMax]...)
	overflow = append(overflow, items[tabBarMax:]...)

	for i, item := range overflow {
		if !item.Active {
			continue
		}
		// Swap it with the last primary slot, which keeps the first three
		// (the ones used most) where muscle memory expects them.
		overflow[i] = primary[tabBarMax-1]
		primary[tabBarMax-1] = item
		break
	}
	return primary, overflow
}

// staffNav is what instructors and owners see.
//
// The owner's extra entries — learners, activity, shop — name customers
// and colleagues across the whole school, which is not an instructor's
// business. The routes enforce the same rule, so this is presentation
// rather than the guard.
//
// Settings is on both. An instructor's copy holds only their own
// password, which is the whole reason they need to get there: a page
// nothing links to is a page that does not exist, and changing your own
// password cannot be the one thing you have to be told a URL for.
func staffNav(st Staff, current string) []navItem {
	items := []navItem{
		{Label: "Today", Href: "/dashboard", Icon: "today"},
		{Label: "Lessons", Href: "/bookings", Icon: "calendar"},
		{Label: "Hours", Href: "/availability", Icon: "clock"},
	}
	if st.IsOwner() {
		items = append(items,
			navItem{Label: "How it's going", Href: "/insights", Icon: "activity"},
			navItem{Label: "Learners", Href: "/clients", Icon: "people"},
			navItem{Label: "Activity", Href: "/activity", Icon: "activity"},
			navItem{Label: "Shop", Href: "/catalogue", Icon: "tag"},
		)
	}
	return mark(append(items,
		navItem{Label: "Settings", Href: "/settings", Icon: "cog"}), current)
}

// customerNav is what a learner sees.
func customerNav(current string) []navItem {
	return mark([]navItem{
		{Label: "Lessons", Href: "/my-bookings", Icon: "calendar"},
		{Label: "Credit", Href: "/my-credit", Icon: "wallet"},
		{Label: "Details", Href: "/my-account", Icon: "user"},
		{Label: "Book", Href: "/book", Icon: "plus"},
	}, current)
}

// mark flags the current page.
//
// Matched on a name the handler passes rather than on the URL: /bookings and
// /bookings/new are the same section, and comparing paths would light
// nothing on the second.
func mark(items []navItem, current string) []navItem {
	for i := range items {
		switch current {
		case "dashboard":
			items[i].Active = items[i].Href == "/dashboard"
		case "bookings":
			items[i].Active = items[i].Href == "/bookings"
		case "availability":
			items[i].Active = items[i].Href == "/availability"
		case "clients":
			items[i].Active = items[i].Href == "/clients"
		case "activity":
			items[i].Active = items[i].Href == "/activity"
		case "catalogue":
			items[i].Active = items[i].Href == "/catalogue"
		case "settings":
			items[i].Active = items[i].Href == "/settings"
		case "credit":
			items[i].Active = items[i].Href == "/my-credit"
		case "account":
			items[i].Active = items[i].Href == "/my-account"
		}
	}
	return items
}

// chromeFor builds the shell around a fragment, choosing the navigation from
// whoever is signed in. A page with neither — the public booking flow — is
// rendered without this.
func (s *Server) chromeFor(r *http.Request, fragment string, data any, nav string) (chromeData, bool) {
	_, schoolName, _, _ := s.tenant()
	c := chromeData{
		SchoolName: schoolName,
		Inner:      pageData{Fragment: fragment, Data: data},
	}

	if st := staffFrom(r); st.InstructorID != "" {
		c.NavItems = staffNav(st, nav)
		c.WhoAmI = st.Name
		if st.IsOwner() {
			c.WhoAmI += " · owner"
		}
		c.Primary, c.Overflow = splitForTabBar(c.NavItems)
		return c, true
	}
	if cust := customerFrom(r); cust.ClientID != "" {
		c.NavItems = customerNav(nav)
		c.WhoAmI = cust.Name
		c.Primary, c.Overflow = splitForTabBar(c.NavItems)
		c.Tracking = s.tracking
		c.Consented = consentGiven(r)
		c.ConsentAnswered = consentAnswered(r)
		c.Path = r.URL.Path
		return c, true
	}
	return c, false
}
