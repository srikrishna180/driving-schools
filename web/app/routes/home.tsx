import type { Route } from "./+types/home";
import { api } from "~/lib/api.server";
import type { Site } from "~/lib/types";
import { Shell } from "~/components/shell";

export function meta({ loaderData }: Route.MetaArgs) {
  const site = loaderData?.site;
  return [
    { title: `${site?.name ?? "Drive Academy"} Brisbane | Accredited driving lessons QLD` },
    { name: "description", content: site?.description ?? "" },
    { property: "og:type", content: "website" },
  ];
}

/**
 * Loaded on the server, so the HTML a crawler receives is the finished
 * page. This is the whole reason ssr stays on: a client-rendered shell
 * would be worse for search than the server-rendered site it replaces.
 */
export async function loader({ request }: Route.LoaderArgs) {
  const [site, packages] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<Package[]>(request, "/api/v1/packages"),
  ]);
  return { site, packages };
}

type Package = {
  slug: string;
  name: string;
  price: number;
  blurb: string;
  includes: string[];
};

const money = (v: number) =>
  v.toLocaleString("en-AU", { style: "currency", currency: "AUD" });

export default function Home({ loaderData }: Route.ComponentProps) {
  const { site, packages } = loaderData;

  // Chosen by slug, not by position, so reordering the list cannot
  // silently change what the home page sells.
  const featured = ["automatic-1-hour-voucher", "automatic-silver-package", "automatic-test-day-package"]
    .map((slug) => packages.find((p) => p.slug === slug))
    .filter((p): p is Package => Boolean(p));

  return (
    <Shell site={site}>
      <section className="relative h-[70vh] min-h-[500px] overflow-hidden">
        <img
          src={site.hero.image}
          alt=""
          className="absolute inset-0 h-full w-full object-cover object-[38%_40%]"
          fetchPriority="high"
        />
        <div className="absolute inset-0 bg-gradient-to-b from-black/60 via-black/50 to-black/60" />
        <div className="relative z-10 mx-auto flex h-full max-w-6xl items-center px-4 sm:px-6 lg:px-0">
          <div className="max-w-xl space-y-5">
            <p className="text-sm font-bold uppercase tracking-[0.24em] text-white sm:text-base">
              {site.hero.kicker}
            </p>
            <h1 className="text-4xl font-extrabold leading-tight text-white sm:text-5xl">
              {site.hero.title}
            </h1>
            <p className="text-base leading-relaxed text-slate-100 sm:text-lg">{site.hero.body}</p>
            <div className="flex flex-wrap items-center gap-4 pt-2">
              <a
                href="/book"
                className="inline-flex items-center justify-center rounded-full bg-brand px-8 py-3.5 text-base font-bold uppercase tracking-[0.18em] text-white shadow-xl hover:bg-brand-lift"
              >
                Book a Lesson
              </a>
              <a
                href="/packages"
                className="inline-flex items-center justify-center rounded-full border-2 border-white/80 px-6 py-3 text-sm font-semibold uppercase tracking-[0.18em] text-white hover:bg-white/10"
              >
                View Packages
              </a>
            </div>
          </div>
        </div>
      </section>

      <section className="bg-white py-14 sm:py-16">
        <div className="mx-auto max-w-6xl px-4 sm:px-6 lg:px-0">
          <div className="text-center">
            <h2 className="text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">
              Packages &amp; Pricing
            </h2>
            <p className="mt-2 text-2xl font-bold text-slate-900 sm:text-3xl">
              Simple pricing that grows with you
            </p>
          </div>

          <div className="mt-10 grid gap-6 sm:grid-cols-3">
            {featured.map((p) => (
              <article
                key={p.slug}
                className="flex flex-col rounded-3xl border border-slate-200 bg-white p-6 shadow-lg transition-shadow hover:shadow-2xl"
              >
                <p className="text-xs font-semibold uppercase tracking-[0.18em] text-slate-500">
                  {p.name}
                </p>
                <p className="mt-1 text-xs text-slate-600">{p.blurb}</p>
                <p className="mt-3 text-3xl font-bold text-slate-900">{money(p.price)}</p>
                <ul className="mt-4 flex-1 space-y-2 text-sm text-slate-700">
                  {p.includes.map((line) => (
                    <li key={line} className="flex items-start gap-2">
                      <span className="text-brand">✓</span>
                      <span>{line}</span>
                    </li>
                  ))}
                </ul>
                {/* The slug comes from the API, so a card cannot link to a
                    checkout the server has never heard of. */}
                <a
                  href={`/packages/${p.slug}`}
                  className="mt-5 inline-flex items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-md hover:bg-brand-lift"
                >
                  Buy now
                </a>
              </article>
            ))}
          </div>
        </div>
      </section>

      <section className="bg-[#f5f7fb] py-14 sm:py-16">
        <div className="mx-auto max-w-6xl px-4 sm:px-6 lg:px-0">
          <h2 className="text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">
            Why Choose Us
          </h2>
          <p className="mt-2 text-2xl font-bold text-slate-900 sm:text-3xl">
            Confidence on the road starts here
          </p>
          <div className="mt-6 grid gap-5 sm:grid-cols-2">
            {site.features.map((f) => (
              <div key={f.Title}>
                <p className="text-sm font-semibold text-slate-900">{f.Title}</p>
                <p className="mt-1 text-[13px] leading-relaxed text-slate-600">{f.Body}</p>
              </div>
            ))}
          </div>
        </div>
      </section>
    </Shell>
  );
}
