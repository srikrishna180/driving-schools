import type { Route } from "./+types/clients._index";
import { api } from "~/lib/api.server";
import { requireStaff } from "~/lib/staff.server";
import { StaffShell } from "~/components/staff-shell";
import { money } from "~/lib/format";
import { formatDateTime, formatTime, clockOf } from "~/lib/time";

export function meta() {
  return [{ title: "Learners" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await requireStaff(request, "/clients");
  return { viewer, data: await api<any>(request, "/api/v1/staff/clients") };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { viewer, data } = loaderData;
  return (
    <StaffShell staff={{ name: viewer.name ?? "", role: viewer.role ?? "", isOwner: viewer.role === "owner" }} current="clients">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <h1 className="font-head text-2xl font-bold tracking-tight">Learners</h1>
        <a href="/bookings/new" className="rounded-lg border border-accent bg-accent px-3 py-1.5 text-[13px] font-semibold text-on-accent no-underline">Take a booking</a>
      </header>

      <form method="get" className="mt-5">
        <input name="q" defaultValue={data.query} placeholder="Search by name, email or phone"
               aria-label="Search learners"
               className="w-full rounded-lg border border-line bg-surface px-3 py-2 text-sm" />
      </form>

      {data.rows.length === 0 ? (
        <div className="mt-6 rounded-xl border border-dashed border-line-firm bg-surface px-6 py-12 text-center">
          <p className="font-head text-base font-semibold">
            {data.query ? `Nobody matches “${data.query}”` : "No learners yet"}
          </p>
          <p className="mt-1 text-sm text-ink-2">
            {data.query ? "Try a name, an email or a phone number." : "Anyone who books appears here with their history and credit."}
          </p>
        </div>
      ) : (
        <div className="mt-5 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
          {data.rows.map((c: any) => (
            <div key={c.ID} className="flex flex-wrap items-center gap-3 px-[18px] py-3">
              <span className="min-w-0 flex-1">
                <a href={`/clients/${c.ID}`} className="text-sm font-semibold text-ink no-underline hover:text-accent-ink">{c.Name}</a>
                {c.Guest && <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-2">guest</span>}
                <span className="block truncate text-xs text-ink-2">{c.Email}{c.Phone ? ` · ${c.Phone}` : ""}</span>
              </span>
              <span className="text-xs text-ink-2">{c.Bookings} {c.Bookings === 1 ? "booking" : "bookings"}</span>
              {c.Credit > 0 && (
                <span className="rounded-full bg-good-soft px-2.5 py-0.5 text-[11.5px] font-semibold text-good">
                  {money(c.Credit)} credit
                </span>
              )}
            </div>
          ))}
        </div>
      )}
    </StaffShell>
  );
}
