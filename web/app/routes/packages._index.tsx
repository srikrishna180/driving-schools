import type { Route } from "./+types/packages._index";
import { api } from "~/lib/api.server";
import type { Site, Package } from "~/lib/types";
import { Shell } from "~/components/shell";
import { PageHead, PackageCard } from "~/components/page";
import { money } from "~/lib/format";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [
    { title: `${n} | Packages and pricing` },
    { name: "description", content: "Prepaid driving lesson packages in Brisbane: vouchers, five and ten hour blocks, and test day cover." },
  ];
}

export async function loader({ request }: Route.LoaderArgs) {
  const [site, packages] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<Package[]>(request, "/api/v1/packages"),
  ]);
  return { site, packages };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { site, packages } = loaderData;
  return (
    <Shell site={site}>
      <div className="mx-auto max-w-6xl px-4 py-10 sm:px-6">
        <PageHead
          kicker="Packages"
          title="Buy a block and pay less per hour"
          lede="Credit never expires and can be used on any lesson length."
        />
        <div className="mt-10 grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
          {packages.map((p) => (
            <PackageCard key={p.slug} {...p} money={money} />
          ))}
        </div>
      </div>
    </Shell>
  );
}
