/** The legal pages share a column width and type scale. */
export function Prose({
  kicker,
  title,
  children,
}: {
  kicker: string;
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="min-h-screen bg-white">
      <div className="mx-auto max-w-3xl px-4 py-10 sm:px-6">
        <p className="text-[11px] font-semibold uppercase tracking-[0.22em] text-slate-500">{kicker}</p>
        <h1 className="mt-2 text-3xl font-bold tracking-tight text-slate-900">{title}</h1>
        <div className="[&_a]:font-semibold [&_a]:text-brand [&_h2]:mt-10 [&_h2]:text-lg [&_h2]:font-bold [&_h2]:text-slate-900 [&_li]:text-sm [&_li]:leading-relaxed [&_li]:text-slate-600 [&_p]:mt-3 [&_p]:text-sm [&_p]:leading-relaxed [&_p]:text-slate-600 [&_ul]:mt-3 [&_ul]:list-disc [&_ul]:space-y-2 [&_ul]:pl-5">
          {children}
        </div>
      </div>
    </div>
  );
}

export function Legal({ email }: { email: string }) {
  return (
    <>
      <h2>Vouchers</h2>
      <ul>
        <li>Vouchers are non-refundable and cannot be redeemed for cash.</li>
        <li>Unused vouchers cannot be transferred between clients.</li>
      </ul>

      <h2>Fees</h2>
      <ul>
        <li>
          Credit card security is implemented using secure SSL encryption on all transactions and
          processed using a secure, trusted, PCI compliant payment gateway.
        </li>
        <li>All fees and transactions are in Australian Dollars.</li>
      </ul>

      <h2>General conditions</h2>
      <ul>
        <li>Your use of this website is at your sole risk, on an "as is" and "as available" basis.</li>
        <li>
          Verbal, physical, written or other abuse of any Drive Academy customer, employee, member,
          instructor, officer or external contractor will result in immediate account termination.
        </li>
        <li>
          Drive Academy does not warrant that the website will be uninterrupted, timely, secure or
          error-free.
        </li>
      </ul>

      <p className="mt-10 text-xs text-slate-500">
        Questions about these terms? Email <a href={`mailto:${email}`}>{email}</a>.
      </p>
    </>
  );
}
