/**
 * The three screens that are still edited on the Go server.
 *
 * Availability, settings and team are write-heavy: the working week with
 * its breaks and one-off hours, ownership transfer, staff removal,
 * invitations. Each has rules that already live in one tested place, and
 * reimplementing the forms here would mean two implementations of the
 * same guards while both front ends exist — which is the drift this
 * rewrite is meant to end.
 *
 * So this reads from the API and hands editing to the server-rendered
 * screen, rather than pretending to be finished. When the HTML side is
 * retired these become ordinary React forms against endpoints that
 * already exist.
 */
export function Managed({
  title,
  screen,
  data,
}: {
  title: string;
  screen: string;
  data: any;
}) {
  const app = "https://drive-academy-go.fly.dev";
  return (
    <>
      <h1 className="font-head text-2xl font-bold tracking-tight">{title}</h1>

      <Summary screen={screen} data={data} />

      <div className="mt-6 rounded-xl border border-line bg-surface p-5">
        <p className="text-sm font-semibold">Editing happens on the booking app</p>
        <p className="mt-1 text-sm text-ink-2">
          This screen has rules that live in one tested place — the working week and its breaks,
          ownership transfer, staff removal. Rather than keep two versions of those guards while
          both front ends are live, editing stays there until the old one is retired.
        </p>
        <a
          href={`${app}/${screen}`}
          className="mt-4 inline-flex rounded-lg border border-accent bg-accent px-3 py-1.5 text-[13px] font-semibold text-on-accent no-underline hover:brightness-110"
        >
          Open {title.toLowerCase()}
        </a>
      </div>
    </>
  );
}

function Summary({ screen, data }: { screen: string; data: any }) {
  if (screen === "availability") {
    const days = (data?.Days ?? []).filter((d: any) => d?.On);
    return (
      <div className="mt-5 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
        {days.length === 0 ? (
          <p className="px-[18px] py-7 text-center text-sm text-ink-3">No working week set.</p>
        ) : (
          days.map((d: any, i: number) => (
            <div key={i} className="flex items-center gap-3 px-[18px] py-3 text-sm">
              <span className="w-28 font-semibold">{d.Label ?? d.Name}</span>
              <span className="text-ink-2">
                {d.Start} – {d.End}
                {d.BreakStart ? ` · lunch ${d.BreakStart}–${d.BreakEnd}` : ""}
              </span>
            </div>
          ))
        )}
      </div>
    );
  }

  if (screen === "settings") {
    const team = data?.Team ?? [];
    return (
      <div className="mt-5 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
        {team.map((m: any) => (
          <div key={m.ID} className="flex flex-wrap items-center gap-3 px-[18px] py-3 text-sm">
            <span className="min-w-0 flex-1">
              <strong>{m.Name}</strong>
              {m.Role === "owner" && (
                <span className="ml-2 rounded-full bg-good-soft px-2 py-0.5 text-[11px] font-semibold text-good">owner</span>
              )}
              {m.Deactivated && (
                <span className="ml-2 rounded-full bg-crit-soft px-2 py-0.5 text-[11px] font-semibold text-crit">removed</span>
              )}
              <span className="block truncate text-xs text-ink-2">{m.Email}</span>
            </span>
            {!m.Deactivated && (
              <span className="tabular font-mono text-sm">${m.HourlyRate?.toFixed(2)}</span>
            )}
          </div>
        ))}
      </div>
    );
  }

  const members = data?.Members ?? data?.Team ?? [];
  return (
    <div className="mt-5 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
      {members.length === 0 ? (
        <p className="px-[18px] py-7 text-center text-sm text-ink-3">Nobody on the team yet.</p>
      ) : (
        members.map((m: any, i: number) => (
          <div key={i} className="flex items-center gap-3 px-[18px] py-3 text-sm">
            <span className="min-w-0 flex-1">
              <strong>{m.Name}</strong>
              <span className="block truncate text-xs text-ink-2">{m.Email}</span>
            </span>
            <span className="text-xs text-ink-2">{m.Role}</span>
          </div>
        ))
      )}
    </div>
  );
}
