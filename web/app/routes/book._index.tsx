import type { Route } from "./+types/book._index";
import { api } from "~/lib/api.server";
import type { Site, BookingOptions, Calendar } from "~/lib/types";
import { Shell } from "~/components/shell";
import { money } from "~/lib/format";
import { formatTime, formatDateLong } from "~/lib/time";

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [{ title: `Book a lesson | ${n}` }];
}

/**
 * Every piece of state is in the URL — instructor, duration, month, date —
 * so the page is linkable, the back button works, and a shared link opens
 * on the same slot the sender was looking at.
 */
export async function loader({ request }: Route.LoaderArgs) {
  const url = new URL(request.url);
  const site = await api<Site>(request, "/api/v1/site");

  const instructorParam = url.searchParams.get("instructor") ?? "";
  const options = await api<BookingOptions>(
    request,
    `/api/v1/booking-options?instructor=${encodeURIComponent(instructorParam)}`,
  );

  const instructor = instructorParam || options.instructors[0]?.ID || "";
  const minutes = Number(url.searchParams.get("minutes")) || options.services[0]?.minutes || 60;
  const date = url.searchParams.get("date") ?? "";
  const month = url.searchParams.get("month") ?? "";

  const query = new URLSearchParams({ instructor, minutes: String(minutes) });
  if (date) query.set("date", date);
  if (month) query.set("month", month);
  const calendar = await api<Calendar>(request, `/api/v1/availability?${query}`);

  return { site, options, calendar, instructor, minutes, date };
}

export default function Book({ loaderData }: Route.ComponentProps) {
  const { site, options, calendar, instructor, minutes, date } = loaderData;

  const link = (patch: Record<string, string>) => {
    const q = new URLSearchParams({ instructor, minutes: String(minutes) });
    if (date) q.set("date", date);
    for (const [k, v] of Object.entries(patch)) v ? q.set(k, v) : q.delete(k);
    return `/book?${q}`;
  };

  const chip = (on: boolean) =>
    `inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5 text-[13px] no-underline ${
      on ? "border-brand bg-brand text-white" : "border-slate-300 bg-white text-slate-900 hover:border-slate-400"
    }`;

  return (
    <Shell site={site}>
      <div className="mx-auto max-w-5xl px-4 py-10 sm:px-6">
        <h1 className="text-2xl font-bold tracking-tight text-slate-900">
          Book a lesson with {site.name}
        </h1>
        <p className="mt-1 text-sm text-slate-500">Times shown in {options.timezone}</p>

        {options.instructors.length > 1 && (
          <div className="mt-6">
            <p className="text-[11px] font-semibold uppercase tracking-[0.1em] text-slate-500">Instructor</p>
            <div className="mt-2 flex flex-wrap gap-2">
              {options.instructors.map((p) => (
                <a key={p.ID} href={link({ instructor: p.ID })} className={chip(p.ID === instructor)}>
                  {p.Name}
                </a>
              ))}
            </div>
          </div>
        )}

        <div className="mt-5">
          <p className="text-[11px] font-semibold uppercase tracking-[0.1em] text-slate-500">For</p>
          <div className="mt-2 flex flex-wrap gap-2">
            {options.services.map((svc) => (
              <a key={svc.minutes} href={link({ minutes: String(svc.minutes) })} className={chip(svc.minutes === minutes)}>
                {svc.name} <span className="opacity-70">{money(svc.price)}</span>
              </a>
            ))}
          </div>
        </div>

        <div className="mt-8 grid gap-6 lg:grid-cols-[1.4fr_1fr]">
          <div className="rounded-xl border border-slate-200 bg-white p-4">
            <div className="mb-3 flex items-center gap-2">
              <a href={link({ month: calendar.PrevMonth, date: "" })} aria-label="Previous month"
                 className="grid h-8 w-8 place-items-center rounded-lg border border-slate-200 hover:border-brand">‹</a>
              <strong className="flex-1 text-center">{calendar.MonthLabel}</strong>
              <a href={link({ month: calendar.NextMonth, date: "" })} aria-label="Next month"
                 className="grid h-8 w-8 place-items-center rounded-lg border border-slate-200 hover:border-brand">›</a>
            </div>
            <div className="grid grid-cols-7 gap-1">
              {["M", "T", "W", "T", "F", "S", "S"].map((d, i) => (
                <div key={i} className="pb-1 text-center text-[11px] text-slate-400">{d}</div>
              ))}
              {calendar.Days.map((day, i) =>
                day.Available ? (
                  <a
                    key={i}
                    href={link({ date: day.Date })}
                    className={`grid aspect-square place-items-center rounded-lg border text-[13px] no-underline ${
                      day.Date === date
                        ? "border-brand bg-brand text-white"
                        : "border-brand/20 bg-brand/5 text-slate-900 hover:border-brand"
                    } ${day.InMonth ? "" : "opacity-40"}`}
                  >
                    {day.DayOfMonth}
                  </a>
                ) : (
                  <span key={i} aria-disabled
                        className={`grid aspect-square place-items-center rounded-lg text-[13px] text-slate-300 ${day.InMonth ? "" : "opacity-40"}`}>
                    {day.DayOfMonth}
                  </span>
                ),
              )}
            </div>
          </div>

          <div className="rounded-xl border border-slate-200 bg-white p-4">
            {!date ? (
              <p className="text-sm text-slate-500">Pick a day to see what's free.</p>
            ) : calendar.Times.length === 0 ? (
              <>
                <p className="text-[11px] font-semibold uppercase tracking-[0.1em] text-slate-500">
                  {formatDateLong(date)}
                </p>
                <p className="mt-1 text-sm text-slate-500">Nothing free that day.</p>
              </>
            ) : (
              <>
                <p className="text-[11px] font-semibold uppercase tracking-[0.1em] text-slate-500">
                  {formatDateLong(date)}
                </p>
                <p className="mt-1 text-sm text-slate-500">
                  {calendar.Times.length} {calendar.Times.length === 1 ? "time" : "times"} available
                </p>
                <div className="mt-3 grid gap-1.5">
                  {calendar.Times.map((t) => (
                    <a
                      key={t}
                      // Times come back as clocks ("09:00"); the slot is
                      // identified by the full wall-clock stamp, so the
                      // chosen date is prepended here.
                      href={`/book/confirm?instructor=${instructor}&minutes=${minutes}&start=${encodeURIComponent(`${date}T${t}`)}`}
                      className="block rounded-lg border border-slate-300 bg-white px-3 py-2.5 text-center text-[13px] text-slate-900 no-underline hover:border-brand hover:text-brand"
                    >
                      {formatTime(t)}
                    </a>
                  ))}
                </div>
              </>
            )}
          </div>
        </div>
      </div>
    </Shell>
  );
}
