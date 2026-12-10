import type { Route } from "./+types/booking.success";
import { api } from "~/lib/api.server";
import type { Site } from "~/lib/types";
import { Shell } from "~/components/shell";
import { formatDateTime } from "~/lib/time";

export function meta() {
  // Not a page to index: it exists for one person, once.
  return [{ title: "Payment received" }, { name: "robots", content: "noindex" }];
}

type Found = { found: boolean; bookingId?: string; startTime?: string; instructor?: string };

/**
 * Where Stripe returns the customer.
 *
 * Public: most bookings here are guests, who have no account. Gating it
 * behind a session sent somebody to a login form seconds after their card
 * was charged.
 *
 * It confirms nothing by itself — the webhook fulfils the payment. This
 * only reports what the database already says, because a customer who
 * closes the tab must still get their booking.
 */
export async function loader({ request }: Route.LoaderArgs) {
  const url = new URL(request.url);
  const intent = url.searchParams.get("payment_intent") ?? "";
  const booking = url.searchParams.get("booking") ?? "";

  const site = await api<Site>(request, "/api/v1/site");
  let found: Found = { found: false };
  if (intent || booking) {
    const q = new URLSearchParams();
    if (intent) q.set("payment_intent", intent);
    if (booking) q.set("booking", booking);
    try {
      found = await api<Found>(request, `/api/v1/booking-status?${q}`);
    } catch {
      // Stripe's redirect can beat its own webhook. That is a real state,
      // not an error, and the page says so below.
    }
  }
  return { site, found };
}

export default function Success({ loaderData }: Route.ComponentProps) {
  const { site, found } = loaderData;

  return (
    <Shell site={site}>
      <div className="mx-auto max-w-2xl px-4 py-20 text-center sm:px-6">
        <div className="mx-auto flex h-16 w-16 items-center justify-center rounded-full bg-emerald-50 text-emerald-600">
          <svg className="h-8 w-8" fill="none" stroke="currentColor" strokeWidth={3} viewBox="0 0 24 24" aria-hidden="true">
            <path strokeLinecap="round" strokeLinejoin="round" d="M20 6L9 17l-5-5" />
          </svg>
        </div>
        <p className="mt-6 text-[11px] font-semibold uppercase tracking-[0.22em] text-slate-500">
          Payment received
        </p>

        {found.found ? (
          <>
            <h1 className="mt-2 text-3xl font-bold tracking-tight text-slate-900">Thank you</h1>
            <p className="mt-3 text-sm text-slate-600">
              Your lesson on {formatDateTime(found.startTime ?? "")}
              {found.instructor ? ` with ${found.instructor}` : ""} is confirmed.
            </p>
          </>
        ) : (
          <>
            <h1 className="mt-2 text-3xl font-bold tracking-tight text-slate-900">Thank you</h1>
            {/* Saying "confirmed" for a booking the database has not been
                told about would be claiming something untrue at the exact
                moment the customer is anxious about their money. */}
            <p className="mt-3 text-sm text-slate-600">
              We have your payment. The booking is being written now, and your confirmation email
              will follow in a moment.
            </p>
          </>
        )}

        <div className="mt-8 flex flex-wrap items-center justify-center gap-3">
          <a href="/my-bookings" className="inline-flex items-center justify-center rounded-full bg-brand px-8 py-3.5 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-lg hover:bg-brand-lift">
            My bookings
          </a>
          <a href="/book" className="inline-flex items-center justify-center rounded-full bg-slate-900 px-6 py-3 text-sm font-semibold uppercase tracking-[0.18em] text-white hover:bg-slate-800">
            Book another
          </a>
        </div>
      </div>
    </Shell>
  );
}
