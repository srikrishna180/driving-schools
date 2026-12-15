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
<p>The staff app for driving schools. Today's lessons, the week ahead, your
learners, and what happened in a lesson once it is over — on the phone that
is already in the car with you.</p>

<h2>Who it is for</h2>
<p>Instructors and owners at a driving school that already runs Kerbway's
booking system. It is not a learner app, and there is no public sign-up:
your school creates your account, and you sign in with your work email.</p>

<h2>Getting it</h2>
<p>Kerbway for iPhone is on the App Store. If your school does not use
Kerbway yet, <a href="/support">get in touch</a>.</p>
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
