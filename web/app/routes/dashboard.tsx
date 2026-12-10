import type { Route } from "./+types/dashboard";
import { api } from "~/lib/api.server";
import { requireStaff } from "~/lib/staff.server";
import { StaffShell } from "~/components/staff-shell";
import { money } from "~/lib/format";
import { formatDateTime, formatTime, clockOf } from "~/lib/time";

export function meta() {
  return [{ title: "Dashboard" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  await requireStaff(request, "/dashboard");
  return { data: await api<any>(request, "/api/v1/staff/dashboard") };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { data } = loaderData;
  return (
    <StaffShell staff={data.staff} current="dashboard">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-ink-3">
            {data.todayLabel}
          </p>
          <h1 className="font-head text-2xl font-bold tracking-tight">Today</h1>
        </div>
        <a href="/bookings/new" className="rounded-lg border border-accent bg-accent px-3 py-1.5 text-[13px] font-semibold text-on-accent no-underline hover:brightness-110">
          Take a booking
        </a>
      </header>

      {/* The three figures somebody opening this at 7am actually wants.
          Scoped: an instructor sees their own, the owner the school's. */}
      <div className="mt-6 grid gap-3 sm:grid-cols-3">
        {data.stats.map((s: any, i: number) => (
          <div key={i} className="rounded-xl border border-line bg-surface p-4">
            <p className="text-[11px] font-semibold uppercase tracking-[0.07em] text-ink-3">{s.Label}</p>
            <p className="tabular mt-1.5 font-mono text-[26px] font-semibold leading-none">{s.Value}</p>
            <p className="mt-1.5 text-xs text-ink-2">{s.Note}</p>
          </div>
        ))}
      </div>

      {data.today.length === 0 ? (
        <div className="mt-6 rounded-xl border border-dashed border-line-firm bg-surface px-6 py-12 text-center">
          <p className="font-head text-base font-semibold">Nothing booked today</p>
          <p className="mx-auto mt-1 max-w-sm text-sm text-ink-2">
            A free day. Check your hours are open if you expected lessons, or take one over the phone.
          </p>
          <div className="mt-5 flex flex-wrap justify-center gap-2">
            <a href="/bookings/new" className="rounded-lg border border-accent bg-accent px-3 py-1.5 text-[13px] font-semibold text-on-accent no-underline">Take a booking</a>
            <a href="/availability" className="rounded-lg border border-line bg-surface px-3 py-1.5 text-[13px] text-ink-2 no-underline">Check my hours</a>
          </div>
        </div>
      ) : (
        <div className="mt-6 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
          {data.today.map((b: any) => (
            <div key={b.ID} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-[18px] py-3.5">
              <span className="w-[72px] shrink-0 font-mono text-[15px] font-semibold tabular">
                {formatTime(clockOf(b.StartTime))}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-semibold">{b.ClientName}</span>
                <span className="block truncate text-xs text-ink-2">
                  {data.staff.isOwner ? b.InstructorName : ""}
                  {b.ServiceAddress ? `${data.staff.isOwner ? " · " : ""}${b.ServiceAddress}` : ""}
                </span>
              </span>
              <span className={`rounded-full px-2.5 py-0.5 text-[11.5px] font-semibold ${
                b.Status === "confirmed" ? "bg-good-soft text-good" : b.Status === "no_show" ? "bg-crit-soft text-crit" : "bg-surface-2 text-ink-2"
              }`}>{b.Status}</span>
            </div>
          ))}
        </div>
      )}
    </StaffShell>
  );
}
