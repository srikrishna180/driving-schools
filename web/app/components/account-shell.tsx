import { Form } from "react-router";
import type { Viewer } from "~/lib/types";

const NAV = [
  { label: "Lessons", href: "/my-bookings", key: "bookings" },
  { label: "Credit", href: "/my-credit", key: "credit" },
  { label: "Book", href: "/book", key: "book" },
];

/**
 * The signed-in customer's chrome.
 *
 * Deliberately not the marketing header: a learner who has signed in is
 * in the product, and giving them the brochure's "Book Now" button as the
 * only affordance is how an account area reads as an annex.
 */
export function AccountShell({
  viewer,
  current,
  children,
}: {
  viewer: Viewer;
  current: string;
  children: React.ReactNode;
}) {
  return (
    <div className="min-h-screen bg-ground font-sans text-ink">
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-4xl items-center gap-4 px-4 py-3 sm:px-6">
          <a href="/" className="flex items-center gap-2 no-underline">
            <span className="grid h-8 w-8 place-items-center rounded-lg bg-brand text-xs font-bold text-white">
              DA
            </span>
            <span className="font-head text-sm font-bold text-ink">Drive Academy</span>
          </a>
          <nav className="ml-4 flex gap-1">
            {NAV.map((n) => (
              <a
                key={n.key}
                href={n.href}
                className={`rounded-lg px-2.5 py-1.5 text-[13px] no-underline ${
                  current === n.key ? "bg-accent-soft text-accent-ink" : "text-ink-2 hover:text-ink"
                }`}
              >
                {n.label}
              </a>
            ))}
          </nav>
          <Form method="post" action="/logout" className="ml-auto">
            <button className="text-xs font-semibold text-ink-3 hover:text-ink" type="submit">
              Log out
            </button>
          </Form>
        </div>
      </header>
      <main className="mx-auto max-w-4xl px-4 py-8 sm:px-6">
        {viewer.name && (
          <p className="mb-4 text-xs text-ink-3">Signed in as {viewer.name}</p>
        )}
        {children}
      </main>
    </div>
  );
}
