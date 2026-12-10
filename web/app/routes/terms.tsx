import type { Route } from "./+types/terms";
import { api } from "~/lib/api.server";
import type { Site, Terms } from "~/lib/types";
import { Shell } from "~/components/shell";
import { Prose, Legal } from "~/components/legal";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [{ title: `${n} | Terms of service` }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const [site, terms] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<Terms>(request, "/api/v1/terms"),
  ]);
  return { site, terms };
}

const hours = (h: number) => (h === 1 ? "1 hour" : `${h} hours`);

export default function TermsPage({ loaderData }: Route.ComponentProps) {
  const { site, terms } = loaderData;
  return (
    <Shell site={site}>
      <Prose kicker="Legal" title="Terms of service">
        <p>
          By using this website ("Service") you agree to be bound by these Terms of Service with
          Drive Academy – ABN 17 350 895 401. Drive Academy reserves the right to update and change
          the Terms of Service without notice.
        </p>

        <h2>Cancellation rates</h2>
        {/*
          Rendered from the same schedule that charges the fee. Written as
          prose here, it would drift from what is actually taken — which is
          exactly the defect this replaced: the terms promised 10% inside 24
          hours while the software took 100%.
        */}
        <p>
          Cancelling, not attending or rescheduling a booking with more than{" "}
          {hours(terms.noticeWindow)} notice costs nothing. Inside that, the following charges apply:
        </p>
        <ul>
          {terms.tiers.map((t) => (
            <li key={t.withinHours}>
              Less than {hours(t.withinHours)} notice before the booking will forfeit {t.fee} of the
              booking fee.
            </li>
          ))}
        </ul>
        <p>
          A cancellation does not automatically refund payment of products or services. Any amount
          not subject to the cancellation fee is credited towards your account balance at Drive
          Academy.
        </p>

        <Legal email={site.email} />
      </Prose>
    </Shell>
  );
}
