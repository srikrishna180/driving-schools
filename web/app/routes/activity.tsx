import type { Route } from "./+types/activity";
import { api } from "~/lib/api.server";
import { requireStaff } from "~/lib/staff.server";
import { StaffShell } from "~/components/staff-shell";
import { money } from "~/lib/format";
import { formatDateTime, formatTime, clockOf } from "~/lib/time";

export function meta() {
  return [{ title: "Activity" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await requireStaff(request, "/activity");
  return { viewer, data: await api<any>(request, "/api/v1/staff/activity") };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { viewer, data } = loaderData;
  return (
    <StaffShell staff={{ name: viewer.name ?? "", role: viewer.role ?? "", isOwner: viewer.role === "owner" }} current="activity">
      <h1 className="font-head text-2xl font-bold tracking-tight">Activity</h1>
      {/* Append-only: nothing updates or deletes a row. A log you can
          edit answers no questions. */}
      <p className="mt-1 text-sm text-ink-2">Who changed what, across the whole school.</p>

      {data.rows.length === 0 ? (
        <p className="mt-6 text-sm text-ink-2">Nothing logged yet.</p>
      ) : (
        <div className="mt-5 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
          {data.rows.map((a: any, i: number) => (
            <div key={i} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-[18px] py-3">
              <span className="min-w-0 flex-1 text-sm">{a.Summary}</span>
              <span className="text-xs text-ink-3">{a.ActorName} · {a.Action}</span>
              <span className="text-xs text-ink-3">{a.CreatedAt}</span>
            </div>
          ))}
        </div>
      )}
    </StaffShell>
  );
}
