/**
 * Where the Go API lives.
 *
 * Server-only. Loaders and actions run on the server and call this host
 * directly — no proxy hop, and the browser never learns the address.
 */
export const API_ORIGIN =
  process.env.API_ORIGIN ?? "http://localhost:8080";

/**
 * Call the API from a loader or an action.
 *
 * Forwards the caller's Cookie header so the API sees the same session the
 * browser has. Returns parsed JSON, or throws a Response the route boundary
 * can render — which is how a 404 from the API becomes a 404 page rather
 * than a crash.
 */
export async function api<T>(
  request: Request,
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const headers = new Headers(init.headers);
  const cookie = request.headers.get("cookie");
  if (cookie) headers.set("cookie", cookie);
  if (init.body && !headers.has("content-type")) {
    headers.set("content-type", "application/json");
  }

  const res = await fetch(`${API_ORIGIN}${path}`, { ...init, headers });

  if (!res.ok) {
    // The API answers 404 for somebody else's record rather than 403, so
    // the response cannot be used to discover which ids exist. Passing the
    // status straight through keeps that property.
    let message = "Something went wrong.";
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) message = body.error;
    } catch {
      /* a non-JSON error body is still an error */
    }
    throw new Response(message, { status: res.status });
  }

  return (await res.json()) as T;
}

/**
 * Pass a response's Set-Cookie through to the browser.
 *
 * Sign-in happens on the API, so its cookie has to reach the browser from
 * this origin. Without this the session is set on a host nobody visits.
 */
export function forwardCookies(from: Response, to: Headers): Headers {
  const setCookie = from.headers.getSetCookie?.() ?? [];
  for (const c of setCookie) to.append("set-cookie", c);
  return to;
}
