import type { Route } from "./+types/sitemap[.]xml";
import { api } from "~/lib/api.server";
import type { Package } from "~/lib/types";

/**
 * Generated from the package list the checkout reads, so a package added
 * to config appears here without anyone remembering to add it. A
 * hand-kept sitemap is a list that silently stops matching the routes.
 */
export async function loader({ request }: Route.LoaderArgs) {
  const host = new URL(request.url).host;

  // A preview domain should not be advertising a sitemap at all.
  if (host.endsWith(".vercel.app") || host.startsWith("localhost")) {
    return new Response("Not found", { status: 404 });
  }

  const packages = await api<Package[]>(request, "/api/v1/packages");
  const paths = [
    "/", "/lessons", "/packages", "/testimonials",
    "/service-areas", "/videos", "/contact", "/terms", "/privacy",
    ...packages.map((p) => `/packages/${p.slug}`),
  ];

  const url = (path: string) => {
    const priority = path === "/" ? "1.0" : path.startsWith("/packages") ? "0.8" : "0.6";
    const freq = path === "/" ? "daily" : "weekly";
    return `  <url><loc>https://${host}${path}</loc><changefreq>${freq}</changefreq><priority>${priority}</priority></url>`;
  };

  const body = [
    '<?xml version="1.0" encoding="UTF-8"?>',
    '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">',
    ...paths.map(url),
    "</urlset>",
    "",
  ].join("\n");

  return new Response(body, {
    headers: {
      "content-type": "application/xml; charset=utf-8",
      "cache-control": "public, max-age=3600",
    },
  });
}
