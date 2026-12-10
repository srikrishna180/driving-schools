import type { Route } from "./+types/videos";
import { api } from "~/lib/api.server";
import type { Site, Video } from "~/lib/types";
import { Shell } from "~/components/shell";
import { PageHead } from "~/components/page";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [
    { title: `${n} | Driving test videos` },
    { name: "description", content: "Mock tests, Brisbane test routes and tips, filmed with real learners." },
  ];
}

export async function loader({ request }: Route.LoaderArgs) {
  const [site, videos] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<Video[]>(request, "/api/v1/videos"),
  ]);
  return { site, videos };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { site, videos } = loaderData;
  const order = ["Mock Tests", "Test Routes", "Tips & Tricks", "Student Tests", "Driving Lessons"];
  const categories = order.filter((c) => videos.some((v) => v.Category === c));

  return (
    <Shell site={site}>
      <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6">
        <PageHead
          kicker="Videos"
          title="Mock tests, test routes and tips"
          lede="Filmed with real learners on real Brisbane test routes. They open on YouTube."
        />
        {categories.map((cat) => (
          <div key={cat}>
            <h2 className="mt-12 text-sm font-semibold uppercase tracking-[0.18em] text-slate-500">{cat}</h2>
            <div className="mt-4 grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
              {videos.filter((v) => v.Category === cat).map((v) => (
                <a
                  key={v.ID}
                  href={v.watch}
                  target="_blank"
                  rel="noreferrer"
                  className="group flex flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm hover:shadow-xl"
                >
                  <span className="relative block aspect-video w-full overflow-hidden bg-slate-900">
                    {/* Thumbnail, not an embed: an embed loads Google's
                        player and its cookies on a page that has not asked
                        the visitor about either. */}
                    <img src={v.thumb} alt="" loading="lazy" className="h-full w-full object-cover transition-transform group-hover:scale-105" />
                    <span className="absolute inset-0 flex items-center justify-center bg-black/30">
                      <span className="flex h-14 w-14 items-center justify-center rounded-full bg-brand text-white">▶</span>
                    </span>
                  </span>
                  <span className="flex flex-1 flex-col gap-1.5 px-4 py-4">
                    <span className="text-[10px] font-bold uppercase tracking-[0.16em] text-brand">{v.Category}</span>
                    <span className="text-sm font-semibold leading-snug text-slate-900">{v.Title}</span>
                    <span className="text-xs leading-relaxed text-slate-600">{v.Description}</span>
                  </span>
                </a>
              ))}
            </div>
          </div>
        ))}
      </div>
    </Shell>
  );
}
