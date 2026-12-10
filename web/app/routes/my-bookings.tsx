import type { Route } from "./+types/my-bookings";
import { redirect, useFetcher } from "react-router";
import { api } from "~/lib/api.server";
import type { MyBookings, Viewer } from "~/lib/types";
import { AccountShell } from "~/components/account-shell";
import { money } from "~/lib/format";
import { formatDateTime } from "~/lib/time";

export function meta() {
  return [{ title: "Your lessons" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await api<Viewer>(request, "/api/v1/viewer");
  if (!viewer.signedIn) throw redirect("/login?returnTo=/my-bookings");
  // Staff have their own home. Showing them a customer's account over
  // their own navigation is the wrong product.
  if (viewer.role !== "customer") throw redirect("/dashboard");

  const data = await api<MyBookings>(request, "/api/v1/my-bookings");
  return { viewer, data, moved: new URL(request.url).searchParams.get("moved") === "1" };
}

export async function action({ request }: Route.ActionArgs) {
  const form = await request.formData();
  const id = String(form.get("id") ?? "");
  try {
    const out = await api<{ credited: number; fee: number }>(
      request,
      `/api/v1/my-bookings/${id}/cancel`,
      { method: "POST" },
    );
    return { ok: true as const, ...out };
  } catch (e) {
    const error = e instanceof Response ? await e.text() : "Couldn't cancel that.";
    return { ok: false as const, error };
  }
}

export default function MyBookings({ loaderData, actionData }: Route.ComponentProps) {
  const { viewer, data, moved } = loaderData;
  const fetcher = useFetcher();

  return (
    <AccountShell viewer={viewer} current="bookings">
      {moved && (
        <p className="mb-4 rounded-lg border border-good/20 bg-good-soft px-3 py-2 text-sm text-good" role="status">
          Your lesson has been moved. The price and instructor are unchanged, and no fee applied.
        </p>
      )}
      {actionData?.ok && (
        <p className="mb-4 rounded-lg border border-good/20 bg-good-soft px-3 py-2 text-sm text-good" role="status">
          {money(actionData.credited)} credited to your account
          {actionData.fee > 0 ? `, after a ${money(actionData.fee)} fee.` : " in full."}
        </p>
      )}
      {actionData && !actionData.ok && (
        <p className="mb-4 rounded-lg border border-crit/20 bg-crit-soft px-3 py-2 text-sm text-crit" role="alert">
          {actionData.error}
        </p>
      )}

      {data.credit > 0 && (
        <div className="mb-5 rounded-xl border border-line bg-surface px-4 py-3">
          <div className="flex items-center justify-between">
            <span className="text-sm">Account credit</span>
            <strong className="tabular">{money(data.credit)}</strong>
          </div>
          <p className="mt-1 text-[13px] text-ink-2">
            Used automatically next time you book. <a className="text-accent-ink" href="/my-credit">See where it came from</a>.
          </p>
        </div>
      )}

      <h1 className="font-head text-2xl font-bold tracking-tight">Your lessons</h1>

      {data.upcoming.length === 0 ? (
        <p className="mt-3 text-sm text-ink-2">
          Nothing booked. <a className="text-accent-ink" href="/book">Book a lesson</a>.
        </p>
      ) : (
        <div className="mt-4 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
          {data.upcoming.map((b) => (
            <div key={b.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
              <span className="min-w-0 flex-1">
                <strong className="text-sm">{formatDateTime(b.startTime)}</strong>
                {b.address && <span className="block text-xs text-ink-2">{b.address}</span>}
              </span>
              <span className="tabular text-sm text-ink-2">{money(b.price)}</span>
              {b.canCancel && (
                <>
                  {/* Moving is offered first and framed as the cheaper
                      option, because for most people it is what they
                      actually want — and it costs them nothing. */}
                  <a
                    href={`/my-bookings/${b.id}/reschedule`}
                    className="rounded-lg border border-line bg-surface px-3 py-1.5 text-[13px] text-ink-2 no-underline hover:text-ink"
                  >
                    Move
                  </a>
                  <fetcher.Form method="post">
                    <input type="hidden" name="id" value={b.id} />
                    <button
                      type="submit"
                      onClick={(e) => {
                        if (!confirm(`Cancel this lesson? ${data.policy}`)) e.preventDefault();
                      }}
                      className="rounded-lg border border-line bg-surface px-3 py-1.5 text-[13px] text-ink-2 hover:text-ink"
                    >
                      Cancel
                    </button>
                  </fetcher.Form>
                </>
              )}
            </div>
          ))}
        </div>
      )}

      {data.past.length > 0 && (
        <>
          <h2 className="mt-8 font-head text-lg font-bold">Past</h2>
          <div className="mt-3 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
            {data.past.map((b) => (
              <div key={b.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <span className="min-w-0 flex-1 text-sm text-ink-2">{formatDateTime(b.startTime)}</span>
                <span className="tabular text-sm text-ink-2">{money(b.price)}</span>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-[11.5px] font-semibold ${
                    b.status === "cancelled" ? "bg-crit-soft text-crit" : "bg-surface-2 text-ink-2"
                  }`}
                >
                  {b.status}
                </span>
              </div>
            ))}
          </div>
        </>
      )}
    </AccountShell>
  );
}
