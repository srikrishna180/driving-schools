import type { Route } from "./+types/api.$";
import { API_ORIGIN } from "~/lib/api.server";

/**
 * A same-origin passthrough to the Go API, for calls the browser makes
 * itself — Stripe confirmation, a fetcher submitting a form.
 *
 * Framework-native on purpose: a host's rewrite file would do the same job
 * and tie the deployment to that host. This works unchanged on Vercel, on
 * Fly, or behind anything else.
 *
 * It exists so the browser only ever sees one origin, which buys two
 * things that matter here:
 *
 *   - The session cookie stays first-party. Across two origins it needs
 *     SameSite=None and a parent-domain scope, and that arrangement broke
 *     in development because Vite answered the CORS preflight itself
 *     without Access-Control-Allow-Credentials.
 *   - Google Ads attribution survives. An ad landing on one origin and the
 *     booking completing on another is a cross-domain hop, and the
 *     conversion gets recorded as "direct" instead of against the ad.
 *
 * Most data does NOT come through here: loaders run on the server and call
 * the API directly, so a page render is one hop, not two.
 */
async function proxy({ request, params }: Route.LoaderArgs | Route.ActionArgs) {
  const path = params["*"] ?? "";
  const url = new URL(request.url);
  const target = `${API_ORIGIN}/api/${path}${url.search}`;

  const headers = new Headers(request.headers);
  // The API is reached by its own host; forwarding the browser's Host
  // header would have it build links back to the wrong place.
  headers.delete("host");

  const res = await fetch(target, {
    method: request.method,
    headers,
    body: request.method === "GET" || request.method === "HEAD" ? undefined : request.body,
    // Required by undici whenever a body is streamed rather than buffered.
    // @ts-expect-error -- duplex is not in the DOM RequestInit type yet
    duplex: "half",
    redirect: "manual",
  });

  // Returned as-is, Set-Cookie included, so signing in through a fetcher
  // lands the session on this origin.
  return new Response(res.body, {
    status: res.status,
    headers: res.headers,
  });
}

export const loader = proxy;
export const action = proxy;
