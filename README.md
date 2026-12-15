# Drive Academy

One Go binary: the public website, the booking flow and the signed-in
product, server-rendered with htmx, on one domain.

**This is the source of truth.** Earlier attempts — a separate React
Router marketing site, a separate TypeScript booking app, and a React
Router 8 front end against a JSON API — are all superseded. The React
front end is in git history (removed in the commit that added this
paragraph) if it is ever wanted back; nothing else needs keeping.

The JSON API under /api/v1 stays. It costs nothing, it is tested, and it
is what a phone app or another front end would use.

A port of the React Router booking app to Go and htmx 4. Both stacks read
the **same SQLite file and schema**, so they can run side by side and be
compared directly rather than migrated in one jump.

## Running it

```bash
BETTER_AUTH_SECRET=... DATABASE_PATH=./data/app.db go run ./cmd/server
```

Then http://localhost:8080.

## Tests

```bash
go test ./...                              # pure logic only
PORT_TEST_DB=/path/to/copy.db go test ./... # everything, against a real database
```

Tests that touch the database **skip** without `PORT_TEST_DB`, and want a
*copy* — several of them write.

## Configuration

| Variable | Needed | What happens without it |
|---|---|---|
| `BETTER_AUTH_SECRET` | yes | refuses to start; sessions would be signed with an empty key |
| `DATABASE_PATH` | no | `./data/app.db` |
| `APP_URL` | no | `http://localhost:8080`; used for calendar and guest links |
| `COOKIE_DOMAIN` | no | host-only cookie, the stricter default |
| `STRIPE_SECRET_KEY` / `STRIPE_WEBHOOK_SECRET` | no | payments disabled; checkout says so plainly |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | no | no Google button at all, rather than one that dies |
| `RESEND_API_KEY` / `EMAIL_FROM` | no | mail is logged instead of sent |

Every optional provider is **off unless both of its variables are set**. A
clone that has not signed up for something never ships a broken version of
it.

### Google sign-in

The redirect URI is built as `APP_URL + /api/auth/callback/google`, and it
must match what is registered in the Google console **character for
character**, scheme and port included. The registered URIs are:

```
https://www.driveacademy.au/api/auth/callback/google
http://localhost:5173/api/auth/callback/google
```

The host is **www**, because `APP_URL` is `https://www.driveacademy.au`
(see `deploy/example.env`) and the redirect is built from it. The console
also carried `app.driveacademy.au` for a while; that host is served — the
Caddyfile passes it through and the canonical-host redirect exempts
`/api/` — but nothing ever asks Google to use it, so registering it does
nothing. If `APP_URL` changes, this has to change with it or the callback
comes back as `redirect_uri_mismatch`.

So locally the server has to answer on 5173, not its usual port:

```bash
PORT=5173 APP_URL=http://localhost:5173 \
GOOGLE_CLIENT_ID=... GOOGLE_CLIENT_SECRET=... \
BETTER_AUTH_SECRET=devsecret go run ./cmd/server
```

Both are read at module load, so adding them needs a restart.

**The button is for learners.** The callback refuses an address that
belongs to an active instructor and sends them back to the password form
with a line saying why. An instructor's access is the keys to every
learner's contact details and the school's money, and that boundary
should not rest on whoever controls a Google account carrying the same
address. The refusal happens before anything is linked, so no account row
is left pointing at a staff user.

## Shape

```
cmd/server      main, graceful shutdown
internal/
  domain        pure rules: time, the slot engine, fees, ids
  config        what differs per customer
  store         SQLite, pragmas, BEGIN IMMEDIATE
  booking       create, cancel, reschedule, waitlist, activity log
  schedule      the working week, time off, extra hours
  auth          passwords, sessions, Google OAuth
  guest         bookings without an account, signed links
  payment       Stripe
  email         the messages owed to people
  calendar      the ICS feed
  hx            the htmx 4 contract
  web           handlers and templates
```

`domain` knows nothing about HTTP or SQL and is tested without either.

## Compatibility with the TypeScript app

These are byte-for-byte identical on purpose, and each has a test pinning
it against a value the other stack produced:

- **Password hashes** — scrypt N=16384 **r=16** p=1, salt used as its hex
  *string*, not decoded. Either detail wrong locks out every customer.
- **Session cookies** — `token.base64(HMAC-SHA256(token, secret))`, padded
  standard base64, not base64url.
- **Calendar feed tokens** — staff have already pasted these URLs into
  Google and Apple.
- **Guest links** — a guest's only route back to their own booking.
- **Timestamps** — `activity_log.created_at` is a SQL datetime,
  `waitlist.notified_at` is ISO 8601. Epoch numbers in either column break
  whichever stack reads them second.

## Not ported yet

Apple sign-in. `internal/auth/apple.go` is written and tested — it mints the
ES256 client secret and verifies the identity token — but `cmd/server` only
wires Google, so there is no button. Finishing it is a few lines in `main.go`
plus the two environment variables.

Quoted pricing is **deliberately gone**, not pending: a lesson is priced
before it happens, so the deposit-then-quote flow belongs to trades.

Everything else on the earlier list — packages, inbound calendar sync, staff
invites, password reset — is wired.

## The public website

This binary serves the marketing site as well as the booking app, on one
domain. It used to be a separate React Router deployment on Vercel calling
this app's `/api/public/*` endpoints across origins.

Merging them was not about hosting cost. As two deployments they drifted,
and every drift was visible to a customer:

- The site advertised seven package slugs. The app knew three, and only two
  names matched. "Book Auto" on the home page led to a 404 on the way to
  paying.
- The footer linked to `/services`, which was never a route, and to a logo
  file that 404'd on every page load.
- The navigation rendered nothing at all until a cross-origin request came
  back saying whether you were signed in — on every page, for everyone.
- The contact form's handler was a `TODO` that returned success and sent
  nothing. Every enquiry was discarded.
- The hero streamed several megabytes of stock video from a third party
  before the page was usable, and its declared fallback image did not exist.

Now `internal/marketing` holds the copy, `config.School` holds the prices,
and a price card links to the checkout by the same slug the checkout reads.
A link that does not resolve is a failing test (`marketing_test.go`).

Brochure pages ship no JavaScript. The booking pages render the app's own
fragments inside the website's chrome, so the crossing from brochure to
product does not change the header, the typeface or the brand colour.

The old site's URLs (`/package/<slug>`, `/services`) 301 to their new homes.

## Cancellation fees

The fee is a sliding scale (`domain.FeeTier`), not a single threshold, because
that is what the business publishes: full fee inside 12 hours, 50% inside 18,
10% inside 24. The software charged 100% at all three, so a customer
cancelling a $70 lesson 20 hours ahead was told they would forfeit $7 and
forfeited $70.

The scale lives in `config.School.CancellationTiers` and the terms page
renders from it. That is the actual fix: the old terms were prose in a React
component and the fee was a row in `cancellation_policy`, and nothing
connected them, so they disagreed for as long as anyone cared to look.
`marketing_test.go` fails if the page and the charge diverge.

The narrowest matching tier wins. Taking the widest would charge the full fee
at 23 hours' notice, which is the bug with extra steps. A policy with no tiers
keeps the old single-threshold behaviour untouched, which is every other
deployment.

`NoticeWindow` is the widest tier, and reschedule reads it: moving a booking
has to cost the same notice as cancelling, or it becomes the way around the
policy.

## Styles

The stylesheet is Tailwind v4, built from `styles/site.src.css`:

```bash
npm install && npm run css
```

The generated `internal/web/static/site.css` is committed and embedded in the
binary, so production and the deploy host never run Node — `npm` is a
developer tool here, not a dependency.

This replaced a hand-written stylesheet that reimplemented the design from
memory and did not look like the product. The token block is copied verbatim
from the React app's `app/app.css`, the brochure templates carry the same
Tailwind classes the React components did, and the `@layer components` block
expresses the Go templates' class names using the React app's own primitives
from `app/components/ui.tsx`. The design is the original rather than an
interpretation of it.

Two theming rules:

- The brochure is light only. `app.css` re-themes itself from the viewer's
  dark-mode preference, which is right for the signed-in product and wrong
  for a marketing page designed white — half of it would invert. `.site`
  pins the app tokens to their light values, which is what lets a booking
  form render inside the brochure without going dark.
- The signed-in screens keep dark mode, exactly as the React app had it.

## Caching

Public pages set `s-maxage` with `Vary: Cookie`, so a CDN may hold them for
anonymous visitors. A signed-in response is `private, no-store` instead, and
that is what actually makes this safe: **Cloudflare ignores `Vary` except for
`Accept-Encoding`**, so the `Vary: Cookie` header alone would not stop it
serving one person's navigation to the next visitor. The response itself has
to be uncacheable, and it is.

Assets are fingerprinted — `assetURL` appends a content hash, and a request
carrying one is `immutable` for a year while a bare path gets an hour. The
hash changes exactly when the bytes do, so a new build invalidates every
cache at once and nothing is ever stranded.

Nothing in front of Caddy caches HTML today. Adding a CDN is a DNS change
rather than a code change; a proxy should additionally be told to bypass the
cache when the session cookie is present, so a signed-in visitor is not
served a cached page offering them a login link.

## Deploying

The app runs on a DigitalOcean droplet: one systemd service per school
(`driving-schools@<school>`), with Caddy in front for TLS. There is no
container. The binary is static and carries its own templates, CSS and
timezone data.

First time on a fresh Ubuntu 24.04 box, as root:

```bash
ssh root@<droplet> 'bash -s' < deploy/setup.sh
```

A merge to `main` deploys itself: CI tests and builds the binary, copies
it to the droplet as the `deploy` user and runs `ds-activate`, then checks
that the site answers 200 (see `.github/workflows/ci.yml`).

To deploy by hand from a Mac instead (tests, builds, copies, restarts):

```bash
./deploy/deploy.sh root@<droplet> drive-academy
```

The school lookup (`kerbway-directory`) ships on its own with
`./deploy/deploy-directory.sh root@<droplet>`.

What lives where on the droplet:

- `/usr/local/bin/driving-schools`: the binary
- `/etc/driving-schools/<school>.env`: that school's secrets (see
  `deploy/example.env`)
- `/var/lib/driving-schools/<school>/app.db`: the database
- `/etc/caddy/Caddyfile`: routing, from `deploy/Caddyfile`

Schema changes need no separate step. `store.Open` applies any pending
migrations on boot, before the server listens.

Logs go to the journal: `journalctl -u driving-schools@drive-academy`.

A second instance, `driving-schools@demo` on port 8084, is the App Review
demo school: invented people only, served at `https://kerbway.app/demo`,
listed in the directory by the two demo addresses. It runs the same
binary; `ds-activate` restarts it after each deploy. It has no Stripe,
email or Google keys, so reminders are only logged.

## Analytics, advertising and error reporting

All four are off until their environment variables are set. A clone with
none of them ships no third-party scripts and shows no consent banner —
there is nothing to ask permission for.

```
SENTRY_DSN=https://…        # errors; no cookies, runs without consent
APP_ENV=production          # tags events; defaults to development
GOOGLE_ADS_ID=AW-123456789
GOOGLE_ADS_PAID_LABEL=…     # a booking that took money
GOOGLE_ADS_BOOKING_LABEL=…  # any booking, including credit-paid
GOOGLE_ADS_STARTED_LABEL=…  # reached the card form; leave unset to keep
                            # this one unreported
```

**Nothing loads before consent.** The decision is made on the server, so
a refusal means the script tag was never written into the page rather
than loaded and asked to behave. Many of the people booking here are
sixteen and seventeen. Sentry is the exception and runs regardless: it
sets no cookies, reports only errors, and its payloads are scrubbed of
query strings, cookies, headers and user identity before they leave the
box.

Conversions fire on pages that only exist after the thing happened, so
a refresh or a back button cannot re-fire one, and each carries the
booking id as `transaction_id` for Google to de-duplicate on.

Set the build version so a stack trace can be read against the code:

```bash
go build -ldflags "-X main.version=$(git rev-parse --short HEAD)" ./cmd/server
```
