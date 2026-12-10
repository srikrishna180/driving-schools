import type { Route } from "./+types/service-areas";
import { api } from "~/lib/api.server";
import type { Site } from "~/lib/types";
import { Shell } from "~/components/shell";
import { PageHead, Cta, Rows } from "~/components/page";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [
    { title: `${n} | Service areas` },
    { name: "description", content: "The Brisbane and Logan suburbs Drive Academy collects learners from, and our opening hours." },
  ];
}

export async function loader({ request }: Route.LoaderArgs) {
  const site = await api<Site>(request, "/api/v1/site");
  return { site };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { site } = loaderData;
  const per = Math.ceil(site.suburbs.length / 4);
  const columns = Array.from({ length: 4 }, (_, i) => site.suburbs.slice(i * per, (i + 1) * per));

  return (
    <Shell site={site}>
      <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6">
        <PageHead
          kicker="Service areas"
          title="Where we pick up"
          lede="We collect learners from across Brisbane and Logan. If your suburb isn't listed, call us anyway — we often travel a little further."
        />
        <div className="mt-8 grid gap-x-8 gap-y-1 sm:grid-cols-2 lg:grid-cols-4">
          {columns.map((col, i) => (
            <ul key={i} className="space-y-2">
              {col.map((s) => (
                <li key={s} className="text-sm text-slate-700">{s}</li>
              ))}
            </ul>
          ))}
        </div>
      </div>

      <section className="bg-[#f5f7fb] py-14">
        <div className="mx-auto grid max-w-6xl gap-10 px-4 sm:px-6 lg:grid-cols-2">
          <div>
            <h2 className="text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">
              Opening hours
            </h2>
            <div className="mt-4">
              <Rows items={site.hours.map((h) => ({ label: h.Day, value: h.Hours }))} />
            </div>
          </div>
          <div>
            <h2 className="text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">
              Contact us
            </h2>
            <div className="mt-4">
              <Rows
                items={[
                  { label: "Phone", value: <a className="font-semibold text-brand" href={`tel:${site.phoneDigits}`}>{site.phone}</a> },
                  { label: "Email", value: <a className="text-brand" href={`mailto:${site.email}`}>{site.email}</a> },
                  { label: "Area", value: `${site.suburb}, ${site.region}` },
                ]}
              />
            </div>
            <div className="mt-6"><Cta href="/book">Book a lesson</Cta></div>
          </div>
        </div>
      </section>
    </Shell>
  );
}
