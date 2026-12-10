# web

The front end: React Router 8, server-rendered, deployed on Vercel.

## One origin

`vercel.json` rewrites `/api/*` through to the Go API on Fly. The browser
only ever sees one host, which is not a detail:

- **No CORS, and no cross-site cookie.** The session cookie is first-party,
  so it needs neither `SameSite=None` nor a parent-domain scope. The old
  two-origin arrangement needed both, and broke in development because Vite
  answered the preflight itself without `Access-Control-Allow-Credentials`.
- **Google Ads attribution survives.** An ad landing on the marketing page
  and a booking completing on another origin is a cross-domain hop, and
  without cross-domain tracking configured the conversion is recorded as
  "direct" rather than against the ad that paid for it.

## No Vercel preset

`@vercel/react-router` still pins `@react-router/dev@7` (vercel/vercel#16730),
so it is not installed. Vercel's zero-config React Router support builds v8
SSR without it; the build log noting "preset not detected" is expected.

## Server rendering stays on

`ssr: true`. A client-rendered SPA ships an empty shell and fills it in with
JavaScript, which is worse for search than the server-rendered site this
replaces — and SEO is the reason the marketing pages exist.
