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
<title>Kerbway — booking and management for driving schools</title>
<meta name="description" content="Website, online booking, and a web and iPhone app for driving schools.">
<style>
  *{box-sizing:border-box}
  :root{--brand:#b45309;--brand2:#f59e0b;--ink:#1c1917;--muted:#78716c;--line:#e7e5e4;--soft:#fffbeb;--bg:#fff}
  body{margin:0;font:17px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;color:var(--ink);background:var(--bg)}
  a{color:inherit}
  .wrap{max-width:72rem;margin:0 auto;padding:0 1.25rem}
  nav{display:flex;align-items:center;justify-content:space-between;padding:1.1rem 0}
  .logo{font-weight:800;font-size:1.35rem;letter-spacing:-.02em;text-decoration:none;display:flex;align-items:center;gap:.5rem}
  .logo i{width:1.6rem;height:1.6rem;border-radius:.45rem;background:linear-gradient(135deg,var(--brand2),var(--brand));display:inline-block}
  .btn{display:inline-block;padding:.8rem 1.35rem;border-radius:999px;background:var(--brand);color:#fff;text-decoration:none;font-weight:650}
  .btn.ghost{background:transparent;color:var(--ink);border:1.5px solid var(--line)}
  .btn.sm{padding:.55rem 1rem;font-size:.95rem}
  .hero{display:grid;grid-template-columns:1.05fr .95fr;gap:2rem;align-items:center;padding:3rem 0 4rem}
  h1{font-size:clamp(2.4rem,5.5vw,4rem);line-height:1.03;letter-spacing:-.035em;margin:0 0 1.1rem}
  h1 em{font-style:normal;color:var(--brand)}
  .sub{font-size:1.25rem;color:var(--muted);margin:0 0 1.8rem;max-width:30rem}
  .ctas{display:flex;gap:.75rem;flex-wrap:wrap}
  .phones{position:relative;height:34rem}
  .phones img{position:absolute;width:15.5rem;border-radius:2.2rem;box-shadow:0 30px 60px -20px rgba(28,25,23,.45);border:6px solid #1c1917;background:#1c1917}
  .phones img:first-child{left:8%;top:0;z-index:2}
  .phones img:last-child{right:4%;top:3.5rem;transform:rotate(4deg)}
  .glow{position:absolute;inset:10% 0 0 10%;background:radial-gradient(closest-side,#fde68a,transparent);z-index:0}
  .pillars{display:grid;grid-template-columns:repeat(3,1fr);gap:1rem;margin:0 0 5rem}
  .pillar{border-radius:1.25rem;padding:1.6rem;background:var(--soft);border:1px solid #fde68a}
  .pillar svg{width:2.2rem;height:2.2rem;stroke:var(--brand)}
  .pillar h3{margin:.8rem 0 .25rem;font-size:1.25rem}
  .pillar p{margin:0;color:var(--muted)}
  section{margin:0 0 5rem}
  .eyebrow{color:var(--brand);font-weight:700;text-transform:uppercase;letter-spacing:.08em;font-size:.8rem;margin:0 0 .4rem}
  h2{font-size:clamp(1.8rem,3.5vw,2.5rem);letter-spacing:-.03em;line-height:1.1;margin:0 0 1.75rem}
  .grid{display:grid;grid-template-columns:repeat(4,1fr);gap:1rem}
  .grid.three{grid-template-columns:repeat(3,1fr)}
  .card{border:1px solid var(--line);border-radius:1rem;padding:1.25rem;transition:transform .15s,box-shadow .15s}
  .card:hover{transform:translateY(-2px);box-shadow:0 12px 30px -18px rgba(28,25,23,.35)}
  svg{fill:none;stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round}
  .card svg{width:1.9rem;height:1.9rem;stroke:var(--brand);background:var(--soft);padding:.35rem;border-radius:.6rem;box-sizing:content-box}
  .card h3{margin:.8rem 0 .15rem;font-size:1.05rem}
  .card p{margin:0;color:var(--muted);font-size:.95rem}
  .split{display:grid;grid-template-columns:1fr 1fr;gap:3rem;align-items:center}
  .browser{border-radius:1rem;border:1px solid var(--line);overflow:hidden;box-shadow:0 30px 60px -30px rgba(28,25,23,.4);background:#fff}
  .bar{display:flex;gap:.35rem;padding:.7rem .9rem;background:#f5f5f4;border-bottom:1px solid var(--line)}
  .bar b{width:.65rem;height:.65rem;border-radius:50%;background:#d6d3d1}
  .site{padding:1.4rem}
  .site .hd{display:flex;justify-content:space-between;align-items:center;margin-bottom:1.3rem}
  .site .lg{width:5.5rem;height:.9rem;border-radius:.3rem;background:var(--c,var(--brand))}
  .site .bk{width:4.5rem;height:1.6rem;border-radius:999px;background:var(--c,var(--brand))}
  .site .h{height:1.3rem;width:75%;border-radius:.35rem;background:#292524;margin-bottom:.6rem}
  .site .l{height:.6rem;width:90%;border-radius:.3rem;background:#e7e5e4;margin-bottom:.45rem}
  .site .tiles{display:grid;grid-template-columns:repeat(3,1fr);gap:.6rem;margin-top:1.2rem}
  .site .tiles div{height:4.2rem;border-radius:.6rem;background:color-mix(in srgb,var(--c,var(--brand)) 16%,#fff)}
  .swatches{display:flex;gap:.6rem;margin-top:1.25rem}
  .swatches button{width:2rem;height:2rem;border-radius:50%;border:3px solid #fff;box-shadow:0 0 0 1.5px var(--line);cursor:pointer}
  .swatches button[aria-pressed=true]{box-shadow:0 0 0 2.5px var(--ink)}
  .ticks{list-style:none;padding:0;margin:0;display:grid;gap:.7rem}
  .ticks li{display:flex;gap:.6rem;align-items:center;font-weight:550}
  .ticks li:before{content:"";width:1.35rem;height:1.35rem;flex:none;border-radius:50%;background:var(--brand) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='white' stroke-width='3' stroke-linecap='round'%3E%3Cpath d='m6 12 4 4 8-8'/%3E%3C/svg%3E") center/70% no-repeat}
  .app img{width:16rem;border-radius:2.2rem;border:6px solid #1c1917;box-shadow:0 30px 60px -20px rgba(28,25,23,.45);display:block;margin:0 auto}
  .cta{border-radius:1.5rem;padding:3.5rem 2rem;text-align:center;color:#fff;background:linear-gradient(135deg,#92400e,var(--brand) 55%,var(--brand2))}
  .cta h2{margin-bottom:.6rem}
  .cta p{margin:0 0 1.6rem;opacity:.9;font-size:1.15rem}
  .cta .btn{background:#fff;color:var(--brand)}
  footer{padding:2rem 0 3rem;color:var(--muted);font-size:.9rem;display:flex;gap:1.25rem;flex-wrap:wrap}
  footer a{text-decoration:none}
  @media (max-width:900px){
    .hero,.split{grid-template-columns:1fr}
    .phones{height:27rem;max-width:26rem;margin:0 auto;width:100%}
    .phones img{width:12rem}
    .grid{grid-template-columns:repeat(2,1fr)}
    .grid.three,.pillars{grid-template-columns:1fr}
    .split .browser{order:2}
  }
  @media (max-width:420px){.grid{grid-template-columns:1fr 1fr}.card{padding:1rem}}
</style>
</head>
<body>
<div class="wrap">
<nav>
  <a class="logo" href="/"><i></i>Kerbway</a>
  <a class="btn sm" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Get in touch</a>
</nav>

<header class="hero">
  <div>
    <h1>Run your driving school <em>from one place.</em></h1>
    <p class="sub">Your website, online booking and a staff app. Ready to go, in your colours.</p>
    <div class="ctas">
      <a class="btn" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Book a walkthrough</a>
      <a class="btn ghost" href="#features">See what's included</a>
    </div>
  </div>
  <div class="phones">
    <div class="glow"></div>
    <img src="/static/1-today.jpg" alt="Kerbway app: today's lessons">
    <img src="/static/3-lesson.jpg" alt="Kerbway app: a lesson with pick-up address">
  </div>
</header>

<div class="pillars">
  <div class="pillar"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M18 3l3 3-9 9-3-3z"/><path d="M9 12c-3 0-5 2-5 5 0 1-1 2-2 2 2 2 7 2 8-1 .5-1.5.5-3-1-4"/></svg><h3>Your website</h3><p>Your brand, your words, your domain</p></div>
  <div class="pillar"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/></svg><h3>Online booking</h3><p>Learners book and pay any time</p></div>
  <div class="pillar"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="6" y="2" width="12" height="20" rx="3"/><path d="M11 18h2"/></svg><h3>Web + iPhone app</h3><p>For owners and instructors</p></div>
</div>

<section class="split">
  <div class="browser" id="demo">
    <div class="bar"><b></b><b></b><b></b></div>
    <div class="site">
      <div class="hd"><div class="lg"></div><div class="bk"></div></div>
      <div class="h"></div><div class="l"></div><div class="l" style="width:70%"></div>
      <div class="tiles"><div></div><div></div><div></div></div>
    </div>
  </div>
  <div>
    <p class="eyebrow">Same system, your look</p>
    <h2>Every school gets everything. Only the shop window changes.</h2>
    <ul class="ticks">
      <li>Logo, colours and photos</li>
      <li>Your lessons, prices and suburbs</li>
      <li>Instructors, reviews and videos</li>
      <li>Found on Google</li>
    </ul>
    <div class="swatches" role="group" aria-label="Try a colour">
      <button style="background:#b45309" aria-pressed="true" data-c="#b45309" aria-label="Amber"></button>
      <button style="background:#2563eb" aria-pressed="false" data-c="#2563eb" aria-label="Blue"></button>
      <button style="background:#16a34a" aria-pressed="false" data-c="#16a34a" aria-label="Green"></button>
      <button style="background:#db2777" aria-pressed="false" data-c="#db2777" aria-label="Pink"></button>
      <button style="background:#7c3aed" aria-pressed="false" data-c="#7c3aed" aria-label="Purple"></button>
    </div>
  </div>
</section>

<section id="features">
  <p class="eyebrow">For learners</p>
  <h2>Booking that runs itself</h2>
  <div class="grid"><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4M16 3v4"/></svg><h3>Book online</h3><p>Real free times, 24/7</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="2" y="5" width="20" height="14" rx="2"/><path d="M2 10h20M6 15h4"/></svg><h3>Pay online</h3><p>Card, Apple Pay, Google Pay</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M21 8 12 3 3 8v8l9 5 9-5z"/><path d="M3 8l9 5 9-5M12 13v8"/></svg><h3>Packages</h3><p>Bundles and lesson credit</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h13l-3-3M20 17H7l3 3"/></svg><h3>Self-service</h3><p>Reschedule or cancel</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 3h12M6 21h12M7 3c0 5 10 5 10 9s-10 4-10 9M17 3c0 5-10 5-10 9"/></svg><h3>Waitlist</h3><p>For days that are full</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 8a6 6 0 0 1 12 0c0 7 3 8 3 8H3s3-1 3-8"/><path d="M10 20a2 2 0 0 0 4 0"/></svg><h3>Reminders</h3><p>Email the day before</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 3h10l4 4v14H7z"/><path d="M11 11h6M11 15h6"/></svg><h3>Logbook</h3><p>Hours, receipts, history</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M17 6l3 3"/></svg><h3>Easy sign-in</h3><p>Guest, email or Google</p></div></div>
</section>

<section>
  <p class="eyebrow">For you</p>
  <h2>Everything to run the school</h2>
  <div class="grid three"><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg><h3>Availability</h3><p>Hours, days off, buffers</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11A8 8 0 0 0 6 6L4 8M4 13a8 8 0 0 0 14 5l2-2"/><path d="M4 4v4h4M20 20v-4h-4"/></svg><h3>Calendar sync</h3><p>Google, Apple, Outlook</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9 6h11M9 12h11M9 18h11"/><path d="m4 6 1 1 2-2M4 12l1 1 2-2M4 18l1 1 2-2"/></svg><h3>Your rules</h3><p>Notice, cancellations, fees</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="9" cy="8" r="3.5"/><path d="M2.5 20a6.5 6.5 0 0 1 13 0"/><path d="M16 4.5a3.5 3.5 0 0 1 0 7M18 14a6 6 0 0 1 3.5 6"/></svg><h3>Learners</h3><p>Details, credit, lessons</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 20V10M10 20V4M16 20v-7M22 20H2"/></svg><h3>Insights</h3><p>How the business is going</p></div><div class="card"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3 4 6v6c0 5 3.5 8 8 9 4.5-1 8-4 8-9V6z"/><path d="m9 12 2 2 4-4"/></svg><h3>Staff access</h3><p>Owners and instructors</p></div></div>
</section>

<section class="split app">
  <div>
    <p class="eyebrow">In the car</p>
    <h2>Your day, on your phone</h2>
    <ul class="ticks">
      <li>Today's lessons at a glance</li>
      <li>Tap to call or navigate</li>
      <li>Mark done or no-show</li>
      <li>Same on the web</li>
    </ul>
  </div>
  <img src="/static/4-learners.jpg" alt="Kerbway app: learners list">
</section>

<section class="cta">
  <h2>See it with your school's name on it</h2>
  <p>A quick walkthrough. No obligation.</p>
  <a class="btn" href="mailto:support@kerbway.app?subject=Kerbway%20for%20my%20driving%20school">Get in touch</a>
</section>

<footer>
  <span>© Kerbway</span>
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
