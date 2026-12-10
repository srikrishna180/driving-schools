import type { Route } from "./+types/book.confirm";
import { useState } from "react";
import { useFetcher } from "react-router";
import { loadStripe } from "@stripe/stripe-js";
import { Elements, PaymentElement, useElements, useStripe } from "@stripe/react-stripe-js";
import { api } from "~/lib/api.server";
import type { Site, Quote } from "~/lib/types";
import { Shell } from "~/components/shell";
import { money } from "~/lib/format";
import { formatDateTime } from "~/lib/time";

export function meta() {
  return [{ title: "Confirm your lesson" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const url = new URL(request.url);
  const [site, quote] = await Promise.all([
    api<Site>(request, "/api/v1/site"),
    api<Quote>(request, `/api/v1/quote?${url.searchParams}`),
  ]);
  return { site, quote };
}

/**
 * Hoisted out of the component.
 *
 * loadStripe opens a connection to Stripe; calling it on every render
 * opens a new one each time. And an empty key makes it reject, which in
 * the original app rendered <Elements> as nothing at all — a blank
 * checkout with no error anywhere.
 */
const stripeCache = new Map<string, ReturnType<typeof loadStripe>>();
function stripeFor(key: string) {
  if (!key) return null;
  if (!stripeCache.has(key)) stripeCache.set(key, loadStripe(key));
  return stripeCache.get(key)!;
}

type CheckoutResult =
  | { bookingId: string }
  | { clientSecret: string; publishableKey: string }
  | { error: string };

export default function Confirm({ loaderData }: Route.ComponentProps) {
  const { site, quote } = loaderData;
  const [pay, setPay] = useState<{ clientSecret: string; publishableKey: string } | null>(null);

  return (
    <Shell site={site}>
      <div className="min-h-screen bg-[#f5f7fb]">
        <div className="mx-auto max-w-xl px-4 py-10 sm:px-6">
          <div className="rounded-3xl border border-slate-200 bg-white p-6 shadow-lg sm:p-8">
            <h1 className="text-xl font-bold tracking-tight text-slate-900">Confirm your lesson</h1>

            <dl className="mt-5 grid gap-2 text-sm">
              <Row label="When" value={formatDateTime(quote.start)} />
              <Row label="With" value={quote.instructorName} />
              <Row label="Length" value={`${quote.minutes} min`} />
              <Row label="Price" value={money(quote.price)} />
              {quote.creditToUse > 0 && (
                <Row label="Account credit" value={`− ${money(quote.creditToUse)}`} />
              )}
              {quote.creditToUse > 0 && (
                <Row label="Due now" value={money(quote.dueNow)} strong />
              )}
            </dl>

            {pay ? (
              <Elements
                stripe={stripeFor(pay.publishableKey)}
                options={{ clientSecret: pay.clientSecret }}
              >
                <PayForm amount={quote.dueNow} />
              </Elements>
            ) : (
              <Details quote={quote} onPay={setPay} />
            )}
          </div>
        </div>
      </div>
    </Shell>
  );
}

function Row({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  return (
    <div className="flex justify-between gap-4">
      <dt className="text-slate-500">{label}</dt>
      <dd className={`text-right ${strong ? "font-bold text-slate-900" : "text-slate-900"}`}>{value}</dd>
    </div>
  );
}

function Details({
  quote,
  onPay,
}: {
  quote: Quote;
  onPay: (p: { clientSecret: string; publishableKey: string }) => void;
}) {
  const fetcher = useFetcher<CheckoutResult>();
  const busy = fetcher.state !== "idle";
  const data = fetcher.data;

  if (data && "clientSecret" in data) {
    // Rendered once, then handed up so Elements mounts outside this form.
    queueMicrotask(() => onPay(data));
  }

  const field =
    "w-full rounded-lg border border-slate-300 px-3.5 py-2.5 text-sm outline-none focus:border-brand focus:ring-2 focus:ring-brand/20";
  const label = "text-xs font-semibold uppercase tracking-[0.14em] text-slate-500";

  return (
    <fetcher.Form method="post" action="/book/checkout" className="mt-6 grid gap-4">
      {/* The slot is carried in hidden fields, but the price is NOT: the
          server derives it from the service and the instructor's rate. A
          posted amount was exploitable in the original app. */}
      <input type="hidden" name="instructor" value={quote.instructorId} />
      <input type="hidden" name="minutes" value={quote.minutes} />
      <input type="hidden" name="start" value={quote.start} />

      {data && "error" in data && (
        <p className="rounded-lg bg-red-50 px-4 py-3 text-sm font-medium text-red-700" role="alert">
          {data.error}
        </p>
      )}

      <label className="grid gap-1.5">
        <span className={label}>Your name</span>
        <input name="name" required autoComplete="name" defaultValue={quote.name} className={field} />
      </label>
      <label className="grid gap-1.5">
        <span className={label}>Email</span>
        <input name="email" type="email" required autoComplete="email" defaultValue={quote.email} className={field} />
      </label>
      <label className="grid gap-1.5">
        <span className={label}>Mobile</span>
        <input name="phone" type="tel" required autoComplete="tel" defaultValue={quote.phone} className={field} />
      </label>
      {quote.needsAddress && (
        <label className="grid gap-1.5">
          <span className={label}>Where should we collect you?</span>
          {/* A driving school collects the learner, so this is the job,
              not an optional extra. */}
          <textarea name="address" rows={2} required autoComplete="street-address"
                    defaultValue={quote.address} className={field} />
        </label>
      )}

      <button
        type="submit"
        disabled={busy}
        className="mt-1 inline-flex items-center justify-center rounded-full bg-brand px-8 py-3.5 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-lg hover:bg-brand-lift disabled:opacity-60"
      >
        {busy ? "Just a moment…" : quote.dueNow <= 0 ? "Confirm booking" : `Pay ${money(quote.dueNow)}`}
      </button>
    </fetcher.Form>
  );
}

function PayForm({ amount }: { amount: number }) {
  const stripe = useStripe();
  const elements = useElements();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  return (
    <div className="mt-6 grid gap-4">
      {/* Wallets first: they are one tap, and the card form is the
          fallback rather than the default. Stripe offers whatever the
          account has enabled; this only fixes their order. */}
      <PaymentElement options={{ paymentMethodOrder: ["apple_pay", "google_pay", "card"] }} />
      {error && (
        <p className="rounded-lg bg-red-50 px-4 py-3 text-sm font-medium text-red-700" role="alert">
          {error}
        </p>
      )}
      <button
        type="button"
        disabled={!stripe || busy}
        onClick={async () => {
          if (!stripe || !elements) return;
          setBusy(true);
          const res = await stripe.confirmPayment({
            elements,
            // Same origin, and a route that exists — the original pointed
            // at /booking/thanks, which 404'd on a paying customer.
            confirmParams: { return_url: `${window.location.origin}/booking/success` },
          });
          if (res.error) {
            setError(res.error.message ?? "That payment didn't go through.");
            setBusy(false);
          }
        }}
        className="inline-flex items-center justify-center rounded-full bg-brand px-8 py-3.5 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-lg hover:bg-brand-lift disabled:opacity-60"
      >
        {busy ? "Paying…" : `Pay ${money(amount)}`}
      </button>
    </div>
  );
}
