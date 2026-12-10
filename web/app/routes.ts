import { type RouteConfig, index, route } from "@react-router/dev/routes";

/**
 * Routes.
 *
 * The public site and the signed-in product are one app on one origin, as
 * they are in the Go server this replaces — splitting them is what let the
 * marketing site advertise package slugs the checkout had never heard of.
 */
export default [
  index("routes/home.tsx"),

  route("lessons", "routes/lessons.tsx"),
  route("packages", "routes/packages._index.tsx"),
  route("testimonials", "routes/testimonials.tsx"),
  route("service-areas", "routes/service-areas.tsx"),
  route("videos", "routes/videos.tsx"),

  // Same-origin passthrough for calls the browser makes itself. Loaders
  // reach the API directly and do not come through here.
  route("api/*", "routes/api.$.tsx"),
] satisfies RouteConfig;
