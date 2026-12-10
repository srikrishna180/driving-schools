/** Shared page furniture, so every marketing page opens the same way. */
export function PageHead({
  kicker,
  title,
  lede,
}: {
  kicker: string;
  title: string;
  lede?: string;
}) {
  return (
    <div>
      <p className="text-[11px] font-semibold uppercase tracking-[0.22em] text-slate-500">{kicker}</p>
      <h1 className="mt-2 text-3xl font-bold tracking-tight text-slate-900">{title}</h1>
      {lede && <p className="mt-3 max-w-2xl text-sm leading-relaxed text-slate-600 sm:text-[15px]">{lede}</p>}
    </div>
  );
}

export function Cta({ href, children }: { href: string; children: React.ReactNode }) {
  return (
    <a
      href={href}
      className="inline-flex items-center justify-center rounded-full bg-brand px-8 py-3.5 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-lg hover:bg-brand-lift"
    >
      {children}
    </a>
  );
}

export function Rows({ items }: { items: { label: string; value: React.ReactNode }[] }) {
  return (
    <div className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm">
      {items.map((r, i) => (
        <div
          key={i}
          className="flex items-center justify-between gap-4 border-b border-slate-100 px-5 py-3.5 last:border-b-0"
        >
          <span className="text-sm font-semibold text-slate-900">{r.label}</span>
          <span className="text-sm text-slate-600">{r.value}</span>
        </div>
      ))}
    </div>
  );
}

export function PackageCard({
  slug,
  name,
  blurb,
  price,
  saving,
  includes,
  note,
  money,
}: {
  slug: string;
  name: string;
  blurb: string;
  price: number;
  saving: number;
  includes: string[];
  note?: string;
  money: (v: number) => string;
}) {
  return (
    <article className="flex flex-col rounded-3xl border border-slate-200 bg-white p-6 shadow-lg transition-shadow hover:shadow-2xl">
      <p className="text-xs font-semibold uppercase tracking-[0.18em] text-slate-500">{name}</p>
      <p className="mt-1 text-xs text-slate-600">{blurb}</p>
      <p className="mt-3 text-3xl font-bold text-slate-900">{money(price)}</p>
      {saving > 0 && <p className="mt-1 text-xs font-semibold text-brand">Save {money(saving)}</p>}
      <ul className="mt-4 flex-1 space-y-2 text-sm text-slate-700">
        {includes.map((line) => (
          <li key={line} className="flex items-start gap-2">
            <span className="text-brand">✓</span>
            <span>{line}</span>
          </li>
        ))}
      </ul>
      {note && <p className="mt-3 text-xs leading-relaxed text-slate-500">{note}</p>}
      {/* The slug comes from the API, so a card cannot link to a checkout
          the server has never heard of. */}
      <a
        href={`/packages/${slug}`}
        className="mt-5 inline-flex items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-md hover:bg-brand-lift"
      >
        Buy now
      </a>
    </article>
  );
}
