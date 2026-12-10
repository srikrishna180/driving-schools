import { Form } from "react-router";

type Staff = { name: string; role: string; isOwner: boolean };

const ICONS: Record<string, string> = {
  today: "M3 4h18v17H3zM8 2v4M16 2v4M3 10h18",
  calendar: "M3 4h18v17H3zM8 2v4M16 2v4M3 10h18M8 15h3",
  clock: "M12 3a9 9 0 100 18 9 9 0 000-18zM12 7v5l3 2",
  people: "M16 20v-1a4 4 0 00-4-4H7a4 4 0 00-4 4v1M9.5 3.5a3.5 3.5 0 100 7 3.5 3.5 0 000-7",
  activity: "M3 12h4l3 8 4-16 3 8h4",
  team: "M9 4.5a3.5 3.5 0 100 7 3.5 3.5 0 000-7M2 20v-1a4 4 0 014-4h6a4 4 0 014 4v1",
  cog: "M12 9a3 3 0 100 6 3 3 0 000-6M19.4 15a1.6 1.6 0 00.3 1.8l.1.1a2 2 0 11-2.8 2.8l-.1-.1a1.6 1.6 0 00-2.8 1.2V21a2 2 0 11-4 0v-.1A1.6 1.6 0 007.3 19.7l-.1.1a2 2 0 11-2.8-2.8l.1-.1A1.6 1.6 0 003.1 14H3a2 2 0 110-4h.1a1.6 1.6 0 001.2-2.7l-.1-.1a2 2 0 112.8-2.8l.1.1A1.6 1.6 0 0010 3.1V3a2 2 0 114 0v.1a1.6 1.6 0 002.7 1.2l.1-.1a2 2 0 112.8 2.8l-.1.1A1.6 1.6 0 0021 10h.1a2 2 0 110 4H21a1.6 1.6 0 00-1.6 1z",
};

function Icon({ name }: { name: string }) {
  return (
    <svg className="h-[18px] w-[18px] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor"
         strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={ICONS[name] ?? ICONS.today} />
    </svg>
  );
}

function navFor(staff: Staff) {
  const items = [
    { label: "Today", href: "/dashboard", key: "dashboard", icon: "today" },
    { label: "Lessons", href: "/bookings", key: "bookings", icon: "calendar" },
    { label: "Hours", href: "/availability", key: "availability", icon: "clock" },
  ];
  if (staff.isOwner) {
    items.push(
      { label: "Learners", href: "/clients", key: "clients", icon: "people" },
      { label: "Activity", href: "/activity", key: "activity", icon: "activity" },
      { label: "Team", href: "/team", key: "team", icon: "team" },
      { label: "Settings", href: "/settings", key: "settings", icon: "cog" },
    );
  }
  return items;
}

/**
 * The staff chrome: sidebar from md up, tab bar below.
 *
 * Four destinations plus "More" on a phone — an owner has seven, and seven
 * across 375px is 53px each, under a usable target once padding is off.
 * The active page is pulled onto the bar if it would otherwise hide in the
 * overflow, because a bar highlighting nothing reads as broken.
 */
export function StaffShell({
  staff,
  current,
  children,
}: {
  staff: Staff;
  current: string;
  children: React.ReactNode;
}) {
  const all = navFor(staff).map((n) => ({ ...n, active: n.key === current }));
  let primary = all;
  let overflow: typeof all = [];
  if (all.length > 5) {
    primary = all.slice(0, 4);
    overflow = all.slice(4);
    const i = overflow.findIndex((n) => n.active);
    if (i >= 0) [primary[3], overflow[i]] = [overflow[i], primary[3]];
  }

  return (
    <div className="min-h-screen bg-ground font-sans text-ink">
      <div className="mx-auto flex w-full max-w-[1400px]">
        <aside className="sticky top-0 hidden h-screen w-[244px] shrink-0 flex-col border-r border-line bg-surface md:flex">
          <a href="/" className="flex items-center gap-2.5 px-5 py-5 no-underline">
            <span className="grid h-9 w-9 place-items-center rounded-[10px] bg-accent text-sm font-bold text-on-accent">DA</span>
            <span className="font-head text-[15px] font-bold tracking-tight text-ink">Drive Academy</span>
          </a>
          <nav className="flex flex-1 flex-col gap-0.5 px-3">
            {all.map((n) => (
              <a key={n.key} href={n.href}
                 className={`flex items-center gap-3 rounded-lg px-3 py-2.5 text-[13.5px] font-medium no-underline transition-colors ${
                   n.active ? "bg-accent-soft text-accent-ink" : "text-ink-2 hover:bg-surface-2 hover:text-ink"
                 }`}>
                <Icon name={n.icon} />
                <span>{n.label}</span>
              </a>
            ))}
          </nav>
          <div className="border-t border-line px-3 py-3">
            <p className="px-3 pb-2 text-[11px] text-ink-3">
              {staff.name}{staff.isOwner ? " · owner" : ""}
            </p>
            <Form method="post" action="/logout">
              <button className="w-full rounded-lg px-3 py-2.5 text-left text-[13.5px] font-medium text-ink-2 hover:bg-surface-2 hover:text-ink" type="submit">
                Log out
              </button>
            </Form>
          </div>
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <header className="sticky top-0 z-30 flex items-center gap-3 border-b border-line bg-surface px-4 py-3 md:hidden">
            <a href="/" className="flex items-center gap-2 no-underline">
              <span className="grid h-8 w-8 place-items-center rounded-lg bg-accent text-xs font-bold text-on-accent">DA</span>
              <span className="font-head text-sm font-bold text-ink">Drive Academy</span>
            </a>
            <Form method="post" action="/logout" className="ml-auto">
              <button className="text-xs font-semibold text-ink-3" type="submit">Log out</button>
            </Form>
          </header>
          <main className="min-w-0 flex-1 px-4 pb-24 pt-5 sm:px-6 md:pb-10 md:pt-8">{children}</main>
        </div>
      </div>

      <nav className="fixed inset-x-0 bottom-0 z-40 grid border-t border-line bg-surface pb-[env(safe-area-inset-bottom)] md:hidden"
           style={{ gridTemplateColumns: `repeat(${primary.length + (overflow.length ? 1 : 0)}, minmax(0,1fr))` }}>
        {primary.map((n) => (
          <a key={n.key} href={n.href}
             className={`flex min-h-[56px] flex-col items-center justify-center gap-1 px-1 py-2 text-[10px] font-semibold no-underline ${
               n.active ? "text-accent" : "text-ink-3"
             }`}>
            <Icon name={n.icon} />
            <span className="truncate">{n.label}</span>
          </a>
        ))}
        {overflow.length > 0 && (
          <details className="group relative">
            <summary className="flex min-h-[56px] cursor-pointer list-none flex-col items-center justify-center gap-1 py-2 text-[10px] font-semibold text-ink-3 [&::-webkit-details-marker]:hidden">
              <svg className="h-[18px] w-[18px]" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
                <circle cx="5" cy="12" r="1.4" /><circle cx="12" cy="12" r="1.4" /><circle cx="19" cy="12" r="1.4" />
              </svg>
              <span>More</span>
            </summary>
            <div className="fixed inset-x-0 bottom-[calc(56px+env(safe-area-inset-bottom))] z-50 border-t border-line bg-surface p-2 shadow-[0_-12px_32px_rgba(0,0,0,0.18)]">
              <div className="grid gap-0.5">
                {overflow.map((n) => (
                  <a key={n.key} href={n.href}
                     className={`flex items-center gap-3 rounded-lg px-3 py-3 text-sm font-medium no-underline ${
                       n.active ? "bg-accent-soft text-accent-ink" : "text-ink-2"
                     }`}>
                    <Icon name={n.icon} />
                    <span>{n.label}</span>
                  </a>
                ))}
              </div>
            </div>
          </details>
        )}
      </nav>
    </div>
  );
}

/** Guards every staff route the same way, so one of them cannot quietly
 *  be left open. */
export type StaffData = { staff: Staff };
