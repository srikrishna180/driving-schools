import type { Route } from "./+types/robots[.]txt";

/**
 * robots.txt, decided by the host it is served from.
 *
 * The urgent part is the preview domain. web-eight-alpha-34.vercel.app
 * serves the whole site, and left crawlable it becomes a second copy of
 * the business competing with the real domain for its own name — Google
 * picks one, and it is not always the one you wanted. Every Vercel
 * preview and every deployment URL is blocked outright; the real domain
 * gets the real rules.
 */
export function loader({ request }: Route.LoaderArgs) {
  const host = new URL(request.url).host;
  const isPreview = host.endsWith(".vercel.app") || host.startsWith("localhost");

  const body = isPreview
    ? ["User-agent: *", "Disallow: /", ""].join("\n")
    : [
        "User-agent: *",
        // Transactional, personal and private, in that order.
        "Disallow: /book",
        "Disallow: /booking/",
        "Disallow: /my-bookings",
        "Disallow: /my-credit",
        "Disallow: /my-account",
        "Disallow: /dashboard",
        "Disallow: /bookings",
        "Disallow: /availability",
        "Disallow: /clients",
        "Disallow: /activity",
        "Disallow: /team",
        "Disallow: /settings",
        "Disallow: /login",
        "Disallow: /logout",
        "Disallow: /api/",
        "",
        `Sitemap: https://${host}/sitemap.xml`,
        "",
      ].join("\n");

  return new Response(body, {
    headers: {
      "content-type": "text/plain; charset=utf-8",
      "cache-control": "public, max-age=3600",
    },
  });
}
