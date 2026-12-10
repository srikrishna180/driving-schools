import type { Site } from "~/lib/types";

const NAV = [
  { label: "Lessons", href: "/lessons" },
  { label: "Packages", href: "/packages" },
  { label: "Testimonials", href: "/testimonials" },
  { label: "Service areas", href: "/service-areas" },
  { label: "Videos", href: "/videos" },
  { label: "Contact", href: "/contact" },
];

/**
 * The public site's chrome.
 *
 * Every destination here is a route this app serves. The site this
 * replaces linked to /services, which was never a route, and to a logo
 * file that 404'd on every page load.
 */
export function Shell({ site, children }: { site: Site; children: React.ReactNode }) {
  return (
    <div className="font-sans text-slate-900">
      <header className="sticky top-0 z-40 border-b border-slate-200 bg-white shadow-sm">
        <nav className="mx-auto flex max-w-7xl items-center justify-between gap-4 px-4 py-3.5 sm:px-6 lg:px-8">
          <a href="/" className="flex shrink-0 items-center gap-2">
            <span className="flex h-10 w-10 items-center justify-center rounded-full bg-brand text-lg font-bold text-white">
              DA
            </span>
            <span className="hidden text-base font-bold text-slate-900 sm:block">{site.name}</span>
          </a>

          <div className="hidden items-center gap-6 text-[11px] font-semibold uppercase tracking-[0.15em] lg:flex">
            {NAV.map((item) => (
              <a key={item.href} href={item.href} className="whitespace-nowrap text-slate-600 hover:text-brand">
                {item.label}
              </a>
            ))}
          </div>

          <div className="flex items-center gap-3">
            {/* The scheme is a literal here for the same reason it is in
                the Go templates: a tel: URL assembled as a whole value is
                stripped by html/template, and the call button goes dead. */}
            <a
              href={`tel:${site.phoneDigits}`}
              className="hidden whitespace-nowrap text-sm font-bold text-slate-900 hover:text-brand lg:block"
            >
              {site.phone}
            </a>
            <a
              href="/book"
              className="inline-flex items-center whitespace-nowrap rounded-full bg-brand px-6 py-2.5 text-[11px] font-bold uppercase tracking-[0.16em] text-white shadow-lg hover:bg-brand-dark"
            >
              Book Now
            </a>
          </div>
        </nav>
      </header>

      <main>{children}</main>

      <footer className="mt-16 border-t border-slate-200 bg-slate-950 text-slate-300">
        <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6">
          <div className="flex flex-col items-center justify-between gap-6 sm:flex-row">
            <a href="/" className="flex items-center gap-2 text-white">
              <span className="flex h-10 w-10 items-center justify-center rounded-full bg-brand text-lg font-bold">
                DA
              </span>
              <span className="font-bold">{site.name}</span>
            </a>
            <div className="flex gap-4 text-xs">
              <a href="/terms" className="hover:text-slate-200">Terms of Service</a>
              <a href="/privacy" className="hover:text-slate-200">Privacy Policy</a>
            </div>
          </div>
          <p className="mt-6 text-[11px] text-slate-500">
            &copy; {new Date().getFullYear()} {site.name}. All rights reserved.
          </p>
        </div>
      </footer>
    </div>
  );
}
