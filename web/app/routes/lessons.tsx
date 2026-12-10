import type { Route } from "./+types/lessons";
import { api } from "~/lib/api.server";
import type { Site, LessonPrice, Package } from "~/lib/types";
import { Shell } from "~/components/shell";
import { PageHead, Cta, Rows, PackageCard } from "~/components/page";
import { money } from "~/lib/format";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [
    { title: `${n} | Driving lessons in Brisbane` },
    { name: "description", content: "Manual and automatic driving lessons with TMR accredited instructors, free pick-up and drop-off across Brisbane." },
  ];
}

export async function loader({ request }: Route.LoaderArgs) {
  const [site, prices, packages] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<LessonPrice[]>(request, "/api/v1/lesson-prices"),
    api<Package[]>(request, "/api/v1/packages"),
  ]);
  return { site, prices, packages };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { site, prices, packages } = loaderData;
  return (
    <Shell site={site}>
      <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6">
        <PageHead
          kicker="Lessons"
          title="Manual and automatic lessons across Brisbane"
          lede="Free pick-up and drop-off, accredited instructors, and lessons paced to you."
        />

        <div className="mt-10 grid gap-10 lg:grid-cols-2 lg:items-start">
          <div>
            <h2 className="text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">
              Lesson prices
            </h2>
            <div className="mt-4">
              <Rows
                items={prices.map((p) => ({
                  label: p.name,
                  // Rates differ by instructor, so a figure only the
                  // cheapest charges is marked rather than stated flat.
                  value: (
                    <span className="tabular font-semibold text-slate-900">
                      {p.from ? "from " : ""}
                      {money(p.price)}
                    </span>
                  ),
                }))}
              />
            </div>
            <p className="mt-3 text-xs text-slate-500">
              Prices are per lesson and vary a little by instructor. The packages below work out
              cheaper per hour.
            </p>
            <div className="mt-6">
              <Cta href="/book">Book a lesson</Cta>
            </div>
          </div>
        </div>
      </div>

      <section className="bg-[#f5f7fb] py-14 sm:py-16">
        <div className="mx-auto max-w-6xl px-4 sm:px-6">
          <div className="text-center">
            <h2 className="text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">
              Packages
            </h2>
            <p className="mt-2 text-2xl font-bold text-slate-900 sm:text-3xl">
              Buy a block and pay less per hour
            </p>
          </div>
          <div className="mt-10 grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
            {packages.map((p) => (
              <PackageCard key={p.slug} {...p} money={money} />
            ))}
          </div>
        </div>
      </section>
    </Shell>
  );
}
