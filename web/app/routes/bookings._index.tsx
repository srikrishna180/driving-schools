import type { Route } from "./+types/bookings._index";
import { useFetcher } from "react-router";
import { api } from "~/lib/api.server";
import { requireStaff } from "~/lib/staff.server";
import { StaffShell } from "~/components/staff-shell";
import { money } from "~/lib/format";
import { formatDateTime } from "~/lib/time";

export function meta() {
  return [{ title: "Lessons" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await requireStaff(request, "/bookings");
  const q = new URL(request.url).searchParams.get("q") ?? "";
  const data = await api<any>(request, `/api/v1/staff/bookings?q=${encodeURIComponent(q)}`);
  return { viewer, data };
}

export async function action({ request }: Route.ActionArgs) {
  const form = await request.formData();
  try {
    await api(request, `/api/v1/staff/bookings/${form.get("id")}/action`, {
      method: "POST",
      body: JSON.stringify({ intent: String(form.get("intent") ?? "") }),
    });
    return { ok: true as const };
  } catch (e) {
    return { ok: false as const, error: e instanceof Response ? await e.text() : "Couldn't do that." };
  }
}

export default function Bookings({ loaderData, actionData }: Route.ComponentProps) {
  const { viewer, data } = loaderData;
  const staff = { name: viewer.name ?? "", role: viewer.role ?? "", isOwner: viewer.role === "owner" };
  const fetcher = useFetcher();

  const pill = (s: string) =>
    `rounded-full px-2.5 py-0.5 text-[11.5px] font-semibold ${
      s === "confirmed" ? "bg-good-soft text-good" : s === "no_show" ? "bg-crit-soft text-crit" : "bg-surface-2 text-ink-2"
    }`;

  return (
    <StaffShell staff={staff} current="bookings">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <h1 className="font-head text-2xl font-bold tracking-tight">Lessons</h1>
        <a href="/bookings/new" className="rounded-lg border border-accent bg-accent px-3 py-1.5 text-[13px] font-semibold text-on-accent no-underline">
          Take a booking
        </a>
      </header>

      {actionData && !actionData.ok && (
        <p className="mt-4 rounded-lg border border-crit/20 bg-crit-soft px-3 py-2 text-sm text-crit" role="alert">
          {actionData.error}
        </p>
      )}

      <form method="get" className="mt-5">
        <input name="q" defaultValue={data.query} placeholder="Search by name, email, date or status"
               aria-label="Search lessons"
               className="w-full rounded-lg border border-line bg-surface px-3 py-2 text-sm" />
      </form>

      {data.rows.length === 0 ? (
        <div className="mt-6 rounded-xl border border-dashed border-line-firm bg-surface px-6 py-12 text-center">
          <p className="font-head text-base font-semibold">
            {data.query ? `Nothing matches “${data.query}”` : "No lessons yet"}
          </p>
          <p className="mt-1 text-sm text-ink-2">
            {data.query ? "Try a name, an email, a date, or a status." : "Bookings taken online and over the phone both land here."}
          </p>
        </div>
      ) : (
        <>
          {/* Cards below lg, table from lg — not md. At 768px the 244px
              sidebar leaves about 520px for a table that needs ~700. */}
          <div className="mt-5 grid gap-2 lg:hidden">
            {data.rows.map((b: any) => (
              <div key={b.ID} className="rounded-xl border border-line bg-surface p-4">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <p className="text-sm font-semibold">{formatDateTime(b.StartTime)}</p>
                    <p className="mt-0.5 truncate text-xs text-ink-2">
                      {b.ClientName}{staff.isOwner ? ` · ${b.InstructorName}` : ""}
                    </p>
                  </div>
                  <div className="shrink-0 text-right">
                    <p className="tabular font-mono text-sm font-semibold">{money(b.Price)}</p>
                    <span className={pill(b.Status)}>{b.Status}</span>
                  </div>
                </div>
                <Actions row={b} fetcher={fetcher} />
              </div>
            ))}
          </div>

          <div className="mt-5 hidden overflow-hidden rounded-xl border border-line bg-surface lg:block">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-line text-left text-[11px] font-semibold uppercase tracking-[0.07em] text-ink-3">
                  <th className="px-4 py-2.5">When</th>
                  <th className="px-4 py-2.5">Learner</th>
                  {staff.isOwner && <th className="px-4 py-2.5">Instructor</th>}
                  <th className="px-4 py-2.5 text-right">Price</th>
                  <th className="px-4 py-2.5">Status</th>
                  <th className="px-4 py-2.5"><span className="sr-only">Actions</span></th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {data.rows.map((b: any) => (
                  <tr key={b.ID} className="hover:bg-surface-2">
                    <td className="whitespace-nowrap px-4 py-3 font-medium">{formatDateTime(b.StartTime)}</td>
                    <td className="px-4 py-3">
                      {b.ClientName}
                      {b.ServiceAddress && <span className="block text-xs text-ink-3">{b.ServiceAddress}</span>}
                    </td>
                    {staff.isOwner && <td className="px-4 py-3 text-ink-2">{b.InstructorName}</td>}
                    <td className="tabular whitespace-nowrap px-4 py-3 text-right font-mono">{money(b.Price)}</td>
                    <td className="px-4 py-3"><span className={pill(b.Status)}>{b.Status}</span></td>
                    <td className="px-4 py-3"><Actions row={b} fetcher={fetcher} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </StaffShell>
  );
}

/**
 * One partial for both layouts, so a card and a table can never offer
 * different buttons for the same row.
 *
 * Shown only where the viewer may act — and the server enforces the same
 * rule, so hiding a button is presentation rather than the guard.
 */
function Actions({ row, fetcher }: { row: any; fetcher: ReturnType<typeof useFetcher> }) {
  if (!row.Mine || row.Status !== "confirmed") return null;
  const btn = "rounded-lg border border-line bg-surface px-3 py-1.5 text-[13px] text-ink-2 hover:text-ink";
  return (
    <fetcher.Form method="post" className="mt-3 flex flex-wrap gap-1.5 lg:mt-0 lg:justify-end">
      <input type="hidden" name="id" value={row.ID} />
      <button className={btn} name="intent" value="complete">Done</button>
      <button className={btn} name="intent" value="no_show"
              onClick={(e) => { if (!confirm(`Mark ${row.ClientName} as a no-show? A fee may apply.`)) e.preventDefault(); }}>
        No-show
      </button>
      <button className={btn} name="intent" value="cancel_school"
              onClick={(e) => { if (!confirm(`Cancel this lesson? ${row.ClientName} is credited in full.`)) e.preventDefault(); }}>
        Cancel
      </button>
    </fetcher.Form>
  );
}
