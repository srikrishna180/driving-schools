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

var indexHTML = `<!DOCTYPE html>
<html lang="en-AU">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kerbway — website, booking and staff app for driving schools</title>
<meta name="description" content="Website, online booking, and a web and iPhone app for driving schools.">
<style>
  *{box-sizing:border-box}
  :root{--l:#ffd400;--ink:#111214;--road:#17181b;--road2:#222327;--paper:#f6f4ef;--muted:#6b6a66;--rule:#d9d5cc}
  body{margin:0;font:17px/1.5 "Helvetica Neue",-apple-system,BlinkMacSystemFont,"Segoe UI",Arial,sans-serif;color:var(--ink);background:var(--paper)}
  a{color:inherit}
  .wrap{max-width:70rem;margin:0 auto;padding:0 1.5rem}
  .mark{display:inline-grid;place-items:center;width:1.9rem;height:1.9rem;background:var(--l);color:var(--ink);font-weight:900;font-size:1.15rem;border-radius:.2rem;line-height:1}
  .btn{display:inline-block;padding:.95rem 1.4rem;background:var(--l);color:var(--ink);text-decoration:none;font-weight:700;border-radius:.2rem}
  .btn:hover{background:#fff}
  .link{font-weight:600;text-decoration:none;border-bottom:2px solid currentColor;padding-bottom:1px}

  /* road */
  .road{background:var(--road);color:#f2f1ee;position:relative;overflow:hidden}
  .road:before{content:"";position:absolute;top:0;bottom:0;left:50%;width:6px;margin-left:-3px;
    background:repeating-linear-gradient(to bottom,var(--l) 0 46px,transparent 46px 92px);opacity:.14}
  nav{display:flex;align-items:center;justify-content:space-between;padding:1.4rem 0;position:relative}
  .brand{display:flex;align-items:center;gap:.6rem;text-decoration:none;font-weight:800;font-size:1.3rem;letter-spacing:-.02em}
  nav .link{font-size:.95rem}
  .hero{display:grid;grid-template-columns:1.1fr .9fr;gap:3rem;align-items:end;padding:3.5rem 0 0;position:relative}
  .kicker{font-size:.95rem;color:#b9b7b1;margin:0 0 1.2rem}
  h1{font-size:clamp(2.7rem,6vw,4.6rem);line-height:.98;letter-spacing:-.045em;font-weight:800;margin:0 0 1.5rem}
  h1 span{background:linear-gradient(transparent 62%,rgba(255,212,0,.85) 62%);padding:0 .08em}
  .lede{font-size:1.2rem;color:#cfcdc7;max-width:31rem;margin:0 0 2rem}
  .ctas{display:flex;gap:1.5rem;align-items:center;flex-wrap:wrap;padding-bottom:4.5rem}
  .phone{width:17rem;border-radius:2.4rem;border:7px solid #000;display:block;margin:0 auto -6rem;box-shadow:0 40px 80px -30px #000}
  .kerb{height:14px;background:repeating-linear-gradient(-45deg,var(--l) 0 14px,var(--ink) 14px 28px)}

  /* three things */
  .three{display:grid;grid-template-columns:repeat(3,1fr);border-top:2px solid var(--ink);margin:7rem 0 6rem}
  .three div{padding:1.4rem 1.5rem 0 0}
  .three div+div{padding-left:1.5rem;border-left:1px solid var(--rule)}
  .n{font-size:.85rem;font-weight:700;color:var(--muted);font-variant-numeric:tabular-nums}
  .three h3{font-size:1.5rem;letter-spacing:-.02em;margin:.4rem 0 .3rem}
  .three p{margin:0;color:var(--muted)}

  h2{font-size:clamp(2rem,4vw,3rem);line-height:1.02;letter-spacing:-.04em;margin:0 0 1rem;font-weight:800}
  .intro{color:var(--muted);font-size:1.1rem;max-width:28rem;margin:0}
  section{margin:0 0 7rem}
  .split{display:grid;grid-template-columns:1fr 1fr;gap:4rem;align-items:center}

  /* website mock */
  .browser{background:#fff;border:1px solid var(--rule);box-shadow:0 30px 60px -35px rgba(0,0,0,.35)}
  .bar{display:flex;gap:.35rem;padding:.65rem .8rem;border-bottom:1px solid var(--rule)}
  .bar b{width:.6rem;height:.6rem;border-radius:50%;background:#dcd8cf}
  .bar i{margin-left:.8rem;font:500 .75rem/1 ui-monospace,Menlo,monospace;color:var(--muted);font-style:normal;align-self:center}
  .site{padding:1.4rem}
  .site .hd{display:flex;justify-content:space-between;align-items:center;margin-bottom:1.4rem}
  .site .lg{width:5rem;height:.85rem;background:var(--c,#1f6feb)}
  .site .bk{width:4.5rem;height:1.6rem;background:var(--c,#1f6feb)}
  .site .h{height:1.2rem;width:72%;background:var(--ink);margin-bottom:.6rem}
  .site .l{height:.55rem;width:88%;background:#ebe8e1;margin-bottom:.45rem}
  .site .tiles{display:grid;grid-template-columns:repeat(3,1fr);gap:.6rem;margin-top:1.3rem}
  .site .tiles div{height:4rem;background:color-mix(in srgb,var(--c,#1f6feb) 14%,#fff)}
  .swatches{display:flex;gap:.5rem;margin-top:1.5rem;align-items:center}
  .swatches span{font-size:.9rem;color:var(--muted);margin-right:.3rem}
  .swatches button{width:1.6rem;height:1.6rem;border:0;cursor:pointer;outline-offset:3px}
  .swatches button[aria-pressed=true]{outline:2px solid var(--ink)}
  .plain{list-style:none;padding:0;margin:1.5rem 0 0}
  .plain li{padding:.55rem 0;border-top:1px solid var(--rule);font-weight:550}

  /* spec lists */
  .specs{display:grid;grid-template-columns:1fr 1fr;gap:4rem}
  .specs h3{font-size:.85rem;text-transform:uppercase;letter-spacing:.1em;margin:0 0 .6rem;padding-bottom:.6rem;border-bottom:2px solid var(--ink)}
  .specs ul{list-style:none;padding:0;margin:0}
  .specs li{display:flex;justify-content:space-between;gap:1rem;padding:.85rem 0;border-bottom:1px solid var(--rule)}
  .specs li span{color:var(--muted);text-align:right}

  .app .phone{margin:0 auto}
  .cta{background:var(--l);padding:4rem 2.5rem;display:flex;justify-content:space-between;align-items:center;gap:2rem;flex-wrap:wrap}
  .cta h2{margin:0;max-width:30rem}
  .cta .btn{background:var(--ink);color:#fff}
  .cta .btn:hover{background:#000}
  footer{padding:2.5rem 0 3.5rem;color:var(--muted);font-size:.9rem;display:flex;gap:1.5rem;flex-wrap:wrap;align-items:center}
  footer a{text-decoration:none}

  @media (max-width:860px){
    .hero,.split,.specs{grid-template-columns:1fr}
    .hero{gap:2.5rem}
    .road:before{display:none}
    .ctas{padding-bottom:0}
    .phone{width:14rem}
    .three{grid-template-columns:1fr}
    .three div+div{padding-left:0;border-left:0;border-top:1px solid var(--rule)}
    .three div{padding-bottom:1.2rem}
    .split .browser{order:2}
    .specs{gap:3rem}
    .specs li{flex-direction:column;gap:.1rem}
    .specs li span{text-align:left}
  }
</style>
</head>
<body>
<div class="road">
  <div class="wrap">
    <nav>
      <a class="brand" href="/"><span class="mark">K</span>Kerbway</a>
      <a class="link" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Get in touch</a>
    </nav>
    <header class="hero">
      <div>
        <p class="kicker">For driving schools in Australia</p>
        <h1>The whole school, <span>in one system.</span></h1>
        <p class="lede">A website with online booking for your learners. A web and iPhone app for you and your instructors.</p>
        <div class="ctas">
          <a class="btn" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Book a walkthrough</a>
          <a class="link" href="#included">What's included</a>
        </div>
      </div>
      <img class="phone" src="/static/1-today.jpg" alt="Kerbway app showing today's lessons">
    </header>
  </div>
  <div class="kerb"></div>
</div>

<div class="wrap">
  <div class="three">
    <div><span class="n">01</span><h3>Your website</h3><p>Your name, colours and domain.</p></div>
    <div><span class="n">02</span><h3>Online booking</h3><p>Learners book any time.</p></div>
    <div><span class="n">03</span><h3>Staff app</h3><p>Web and iPhone, same features.</p></div>
  </div>

  <section class="split">
    <div class="browser" id="demo">
      <div class="bar"><b></b><b></b><b></b><i>yourdrivingschool.com.au</i></div>
      <div class="site">
        <div class="hd"><div class="lg"></div><div class="bk"></div></div>
        <div class="h"></div><div class="l"></div><div class="l" style="width:66%"></div>
        <div class="tiles"><div></div><div></div><div></div></div>
      </div>
    </div>
    <div>
      <h2>Same system. Your look.</h2>
      <p class="intro">Every school gets every feature. The website is made to match yours.</p>
      <ul class="plain">
        <li>Logo, colours and photos</li>
        <li>Lessons, prices and suburbs</li>
        <li>Instructors and reviews</li>
        <li>Set up to be found on Google</li>
      </ul>
      <div class="swatches" role="group" aria-label="Try a colour">
        <span>Try it</span>
        <button style="background:#1f6feb" aria-pressed="true" data-c="#1f6feb" aria-label="Blue"></button>
        <button style="background:#d1342f" aria-pressed="false" data-c="#d1342f" aria-label="Red"></button>
        <button style="background:#178a4c" aria-pressed="false" data-c="#178a4c" aria-label="Green"></button>
        <button style="background:#111214" aria-pressed="false" data-c="#111214" aria-label="Black"></button>
        <button style="background:#7a3fd1" aria-pressed="false" data-c="#7a3fd1" aria-label="Purple"></button>
      </div>
    </div>
  </section>

  <section id="included">
    <h2>What's included</h2>
    <p class="intro" style="margin-bottom:2.5rem">The same for every school.</p>
    <div class="specs">
      <div><h3>For learners</h3><ul><li><b>Online booking</b><span>Only times that are genuinely free</span></li><li><b>Lesson packages</b><span>Bundles and credit for later</span></li><li><b>Automatic or manual</b><span>Learners pick the car</span></li><li><b>Reschedule and cancel</b><span>Themselves, within your rules</span></li><li><b>Reminders</b><span>An email the day before</span></li><li><b>Logbook</b><span>Hours, receipts and history</span></li></ul></div>
      <div><h3>For you</h3><ul><li><b>Availability</b><span>Hours, days off, travel buffers</span></li><li><b>Phone bookings</b><span>Book a learner in seconds</span></li><li><b>Your rules</b><span>Notice, cancellations, fees</span></li><li><b>Learners</b><span>Details, credit, lessons</span></li><li><b>Insights</b><span>What each instructor brings in</span></li><li><b>Staff access</b><span>Owners and instructors</span></li></ul></div>
    </div>
  </section>

  <section class="split app">
    <div>
      <h2>Your day, from the driver's seat.</h2>
      <ul class="plain">
        <li>Today's lessons at a glance</li>
        <li>Tap to call or navigate to pick-up</li>
        <li>Mark done or no-show</li>
        <li>The same on the web</li>
      </ul>
    </div>
    <img class="phone" src="/static/3-lesson.jpg" alt="Kerbway app showing a lesson with the pick-up address">
  </section>

  <section class="cta">
    <h2>See it with your school's name on it.</h2>
    <a class="btn" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Get in touch</a>
  </section>

  <footer>
    <span class="brand" style="font-size:1rem"><span class="mark" style="width:1.4rem;height:1.4rem;font-size:.85rem">K</span>Kerbway</span>
    <a href="/support">Support</a>
    <a href="/privacy">Privacy</a>
    <a href="mailto:support@kerbway.app">support@kerbway.app</a>
  </footer>
</div>
<script>
  document.querySelectorAll('.swatches button').forEach(function (b) {
    b.addEventListener('click', function () {
      document.getElementById('demo').style.setProperty('--c', b.dataset.c);
      document.querySelectorAll('.swatches button').forEach(function (o) { o.setAttribute('aria-pressed', o === b); });
    });
  });
</script>
</body>
</html>`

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
