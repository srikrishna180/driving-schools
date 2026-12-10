import type { Route } from "./+types/my-credit";
import { redirect } from "react-router";
import { api } from "~/lib/api.server";
import type { CreditLedger, Viewer } from "~/lib/types";
import { AccountShell } from "~/components/account-shell";
import { money } from "~/lib/format";

export function meta() {
  return [{ title: "Your credit" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await api<Viewer>(request, "/api/v1/viewer");
  if (!viewer.signedIn) throw redirect("/login?returnTo=/my-credit");
  if (viewer.role !== "customer") throw redirect("/dashboard");

  return { viewer, ledger: await api<CreditLedger>(request, "/api/v1/my-credit") };
}

export default function MyCredit({ loaderData }: Route.ComponentProps) {
  const { viewer, ledger } = loaderData;

  return (
    <AccountShell viewer={viewer} current="credit">
      <h1 className="font-head text-2xl font-bold tracking-tight">Your credit</h1>

      <div className="mt-4 rounded-xl border border-line bg-surface p-4">
        <p className="text-[11px] font-semibold uppercase tracking-[0.07em] text-ink-3">Balance</p>
        <p className="tabular mt-1 font-mono text-[28px] font-semibold leading-none">
          {money(ledger.balance)}
        </p>
        <p className="mt-2 text-[13px] text-ink-2">Used automatically next time you book.</p>
      </div>

      {/*
        The ledger, not a balance column. Debits are negative amounts, so
        the balance is a plain SUM — and this list is why it is what it
        is, which is the question people actually have.
      */}
      <h2 className="mt-8 font-head text-lg font-bold">History</h2>
      {ledger.entries.length === 0 ? (
        <p className="mt-2 text-sm text-ink-2">No credit yet.</p>
      ) : (
        <>
          <div className="mt-3 divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
            {ledger.entries.map((e, i) => (
              <div key={i} className="flex items-center gap-3 px-4 py-3">
                <span className="min-w-0 flex-1 text-sm">
                  {e.note || (e.amount > 0 ? "Credit" : "Used")}
                  <span className="block text-xs text-ink-3">
                    {e.createdAt}
                    {e.nonCash && " · not cash"}
                  </span>
                </span>
                <strong className={`tabular text-sm ${e.amount < 0 ? "text-ink-2" : ""}`}>
                  {e.amount > 0 ? "+" : ""}
                  {money(e.amount)}
                </strong>
                <span className="tabular w-20 text-right text-sm text-ink-2">{money(e.running)}</span>
              </div>
            ))}
          </div>
          <p className="mt-2 text-[13px] text-ink-2">
            The right-hand column is your balance after each line.
          </p>
        </>
      )}
    </AccountShell>
  );
}
