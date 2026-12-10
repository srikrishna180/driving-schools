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
  route("contact", "routes/contact.tsx"),
  route("terms", "routes/terms.tsx"),
  route("privacy", "routes/privacy.tsx"),

  route("book", "routes/book._index.tsx"),
  route("book/confirm", "routes/book.confirm.tsx"),
  route("book/checkout", "routes/book.checkout.tsx"),
  route("booking/success", "routes/booking.success.tsx"),

  route("login", "routes/login.tsx"),
  route("logout", "routes/logout.tsx"),
  route("my-bookings", "routes/my-bookings.tsx"),
  route("my-credit", "routes/my-credit.tsx"),

  route("dashboard", "routes/dashboard.tsx"),
  route("bookings", "routes/bookings._index.tsx"),
  route("clients", "routes/clients._index.tsx"),
  route("activity", "routes/activity.tsx"),
  route("availability", "routes/availability.tsx"),
  route("settings", "routes/settings.tsx"),
  route("team", "routes/team.tsx"),

  // Same-origin passthrough for calls the browser makes itself. Loaders
  // reach the API directly and do not come through here.
  route("robots.txt", "routes/robots[.]txt.tsx"),
  route("sitemap.xml", "routes/sitemap[.]xml.tsx"),

  route("api/*", "routes/api.$.tsx"),
] satisfies RouteConfig;
