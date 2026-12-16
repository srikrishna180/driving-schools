package directory

// The three pages App Review looks for before it looks at the app: what
// this is, how to get help, and what happens to the data. They are here
// as strings rather than as a static site because they have to be live
// before the first submission, and the droplet is already serving TLS
// for this domain.
//
// Plain HTML on purpose. A page that needs a build step is a page that
// eventually stops being deployed.

const pageShell = `<!DOCTYPE html>
<html lang="en-AU">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%TITLE% — Kerbway</title>
<style>
  :root { color-scheme: light dark; }
  body {
    font: 17px/1.6 -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif;
    max-width: 38rem; margin: 0 auto; padding: 3rem 1.25rem 6rem;
  }
  h1 { font-size: 2rem; line-height: 1.2; letter-spacing: -0.02em; }
  h2 { font-size: 1.15rem; margin-top: 2.5rem; }
  a { color: #b45309; }
  @media (prefers-color-scheme: dark) { a { color: #fbbf24; } }
  footer { margin-top: 4rem; font-size: 0.9rem; opacity: 0.7; }
  code { font-size: 0.9em; }
  .lead { font-size: 1.2rem; }
  li { margin: 0.35rem 0; }
  .button { display: inline-block; padding: 0.7rem 1.2rem; border-radius: 0.5rem;
    background: #b45309; color: #fff; text-decoration: none; font-weight: 600; }
  @media (prefers-color-scheme: dark) { .button { background: #fbbf24; color: #111; } }
</style>
</head>
<body>
%BODY%
<footer>
  <a href="/">Kerbway</a> · <a href="/support">Support</a> · <a href="/privacy">Privacy</a>
</footer>
</body>
</html>`

func build(title, body string) string {
	out := pageShell
	out = replace(out, "%TITLE%", title)
	out = replace(out, "%BODY%", body)
	return out
}

func replace(s, old, new string) string {
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + new + s[i+len(old):]
		}
	}
	return s
}

var indexHTML = build("Kerbway", `
<h1>Kerbway</h1>
<p class="lead">Everything a driving school runs on, in one place: a website
with online booking for your learners, and a web app and iPhone app for you
and your instructors.</p>

<p>Every school gets the same complete system. What changes is the shop
window: your name, your logo, your colours, your photos and your words.</p>

<p><a class="button" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Talk to us about your school</a></p>

<h2>Your website, your way</h2>
<p>A fast, mobile-friendly website on your own domain, written and laid out
for your school. You choose what it says and how it looks; the booking
system underneath is the same one every Kerbway school uses.</p>
<ul>
  <li>Home page, lessons and packages, instructors, reviews, the suburbs you
      cover, videos, contact form, terms and privacy</li>
  <li>Your branding, photos, opening hours and testimonials</li>
  <li>Built for search: proper page titles, a sitemap and Google-friendly
      structure, so learners nearby can find you</li>
  <li>Optional analytics, only after the visitor agrees to it</li>
</ul>

<h2>Online booking for learners</h2>
<ul>
  <li>Learners pick a lesson, an instructor, automatic or manual, and a
      time that is genuinely free, then pay online</li>
  <li>Card, Apple Pay and Google Pay through Stripe, paid straight to your
      own Stripe account</li>
  <li>Lesson packages and bundles, with credit that learners spend on future
      lessons</li>
  <li>Book as a guest or with an account; sign in with email or Google</li>
  <li>Learners reschedule or cancel themselves, within the rules you set</li>
  <li>A waitlist for days that are full</li>
  <li>Receipts, booking history and logbook hours in their account</li>
  <li>Email confirmations and a reminder the day before every lesson</li>
</ul>

<h2>Running the school</h2>
<ul>
  <li><strong>Dashboard</strong>: today's lessons, the week ahead and what
      needs attention</li>
  <li><strong>Diary and availability</strong>: each instructor's weekly hours,
      extra days, days off and travel buffer between lessons</li>
  <li><strong>Calendar sync</strong>: lessons appear in Google, Apple or
      Outlook calendars, and busy times from a personal calendar block
      bookings automatically</li>
  <li><strong>Bookings</strong>: book a lesson for a learner over the phone,
      add notes, mark lessons done or as a no-show, and refund when needed</li>
  <li><strong>Your rules</strong>: notice periods, how far ahead learners can
      book, cancellation fees and tiers, and your time zone</li>
  <li><strong>Lessons and prices</strong>: edit your lesson types, durations,
      packages and prices yourself</li>
  <li><strong>Learners</strong>: contact details, credit balances, lessons taken
      and lessons coming up</li>
  <li><strong>Staff</strong>: add instructors, choose who is an owner, and
      remove access when someone leaves</li>
  <li><strong>Insights</strong>: the handful of figures that tell you how
      the business is going, including what each instructor brings in</li>
  <li><strong>Activity log</strong>: who changed what, and when</li>
</ul>

<h2>Web app and iPhone app</h2>
<p>Owners and instructors can do their work from any browser, or from the
Kerbway iPhone app: today's lessons, the week ahead, learner details with
one tap to call or open the pick-up address in Maps, and recording what
happened in each lesson. The app is for school staff, not learners, and your
school creates each account.</p>

<h2>Looked after for you</h2>
<ul>
  <li>Hosting, security updates and your domain's certificate are handled
      for you</li>
  <li>Each school runs on its own separate system with its own data</li>
  <li>New features reach every school, without anyone having to do
      anything</li>
</ul>

<h2>Get started</h2>
<p>Tell us about your school and we will show you around. Email
<a href="mailto:support@kerbway.app">support@kerbway.app</a>.</p>
<p>Already a Kerbway school and need help? See <a href="/support">Support</a>.</p>
`)

var supportHTML = build("Support", `
<h1>Support</h1>

<h2>I can't sign in</h2>
<p>Use the email address your school set you up with. If the app cannot
find a driving school for your address, it asks for a school code: your
school's owner has it, and it is the same for everybody there. If you work
at two schools with one email address, tap "Not your school?" and enter the
other school's code.</p>

<h2>I've forgotten my password</h2>
<p>Passwords are reset from your school's own Kerbway website, not in the
app. Your school's owner can also send you a reset link.</p>

<h2>I've left the school / lost my phone</h2>
<p>Ask your school's owner to remove you, or to reset your password — both
revoke the phone's access immediately. Signing out in the app does the same
thing for that phone.</p>

<h2>Deleting my account</h2>
<p>In the app, go to Settings and tap Delete account. See the
<a href="/privacy">privacy policy</a> for what that removes.</p>

<h2>Anything else</h2>
<p>Email <a href="mailto:support@kerbway.app">support@kerbway.app</a> and
say which school you are at. We answer on Australian business days.</p>
`)

var privacyHTML = build("Privacy", `
<h1>Privacy</h1>
<p><em>Last updated 16 December 2026.</em></p>

<h2>The short version</h2>
<p>Kerbway runs each driving school's booking server on the school's behalf.
The app shows and changes what is on your school's server. We use that data
only to run the service for your school. We do not sell it, and there is no
analytics, advertising or tracking code in the app.</p>

<h2>What the app sends, and where</h2>
<p>When you sign in, the app sends the email address you typed to
<code>kerbway.app</code> so it can look up which school's server to talk
to. That lookup is not stored and not logged. Everything after that goes to
your school's server, which Kerbway hosts for the school.</p>

<h2>What is collected</h2>
<p>To work, the app uses these, all linked to the person they belong to and
used only to run the service:</p>
<ul>
<li><strong>Staff:</strong> your name, email address and password (stored
hashed), and a record of what you changed, such as marking a lesson done.</li>
<li><strong>Learners:</strong> name, email address, phone number and pickup
address, so staff can find and contact the learner they are teaching.</li>
</ul>
<p>None of it is used for tracking or shared with advertisers or data
brokers.</p>

<h2>Who controls it</h2>
<p>Your school decides what is kept and who can see it. Kerbway stores it for
the school. For a copy of your data, ask your school, or write to us at the
address below. If you are a learner, contact the school you booked with.</p>

<h2>Deleting your account</h2>
<p>Staff can delete their account in the app, under Settings, Delete
account. That removes your email address, password and calendar link, and
signs you out everywhere. Your name stays on lessons you already taught,
because that is the school's record of who taught them. A school's owner
cannot delete their account from the app, because the school needs an
owner. Transfer ownership in the web dashboard first, or write to us to
close the school.</p>

<h2>What is kept on the phone</h2>
<p>A sign-in token, in the iOS Keychain, so you are not asked for a password
every time you open the app, and the name of your school. Signing out
deletes the token and revokes it on the server. Deleting the app removes
everything the app put on the phone.</p>

<h2>Children</h2>
<p>The app is for driving-school staff and is not directed at children.</p>

<h2>Changes</h2>
<p>If this policy changes we will update this page and the date at the top.</p>

<h2>Contact</h2>
<p><a href="mailto:privacy@kerbway.app">privacy@kerbway.app</a></p>
`)
