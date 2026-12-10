import type { Route } from "./+types/testimonials";
import { api } from "~/lib/api.server";
import type { Site, Testimonial } from "~/lib/types";
import { Shell } from "~/components/shell";
import { stars, initial } from "~/lib/format";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [
    { title: `${n} | Student reviews` },
    { name: "description", content: "Reviews from Brisbane learners who passed their driving test with Drive Academy." },
  ];
}

export async function loader({ request }: Route.LoaderArgs) {
  const [site, reviews] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<Testimonial[]>(request, "/api/v1/testimonials"),
  ]);
  return { site, reviews };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { site, reviews } = loaderData;
  return (
    <Shell site={site}>
      <div className="min-h-screen bg-[#f5f7fb]">
        <div className="mx-auto max-w-3xl px-4 py-10 sm:px-6">
          <h1 className="text-2xl font-bold tracking-tight text-slate-900">What our learners say</h1>
          <p className="mt-2 flex flex-wrap items-center gap-2 text-sm text-slate-600">
            <span className="text-star" aria-hidden="true">{stars(5)}</span>
            {site.rating.toFixed(1)} out of 5, from {site.reviews} reviews.
          </p>
          <div className="mt-6 grid gap-4">
            {reviews.map((t, i) => (
              <article
                key={i}
                className="flex gap-4 rounded-2xl bg-white px-4 py-4 shadow-sm ring-1 ring-slate-100 sm:px-5 sm:py-5"
              >
                <div className="mt-1 flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-slate-100 text-[10px] font-semibold text-slate-400 sm:h-12 sm:w-12">
                  {initial(t.Name)}
                </div>
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <p className="text-sm font-semibold text-slate-900">{t.Name}</p>
                    <span className="text-star" aria-label={`${t.Rating} out of 5`}>
                      {stars(t.Rating)}
                    </span>
                  </div>
                  {/* Reproduced as written. Tidying a review into marketing
                      voice is how a review page stops reading as real. */}
                  <p className="mt-2 text-sm leading-relaxed text-slate-700">{t.Text}</p>
                </div>
              </article>
            ))}
          </div>
        </div>
      </div>
    </Shell>
  );
}
