import type { Route } from "./+types/book.checkout";
import { redirect } from "react-router";
import { api } from "~/lib/api.server";

/**
 * Takes the booking.
 *
 * A resource route with no component: the confirm page posts here with a
 * fetcher and branches on what comes back. Two outcomes — booked outright
 * when credit covers it, or a Stripe client secret for the remainder.
 */
export async function action({ request }: Route.ActionArgs) {
  const form = await request.formData();

  // The slot identifies what is being bought. The price is the server's
  // to decide and is never sent from here.
  const query = new URLSearchParams({
    instructor: String(form.get("instructor") ?? ""),
    minutes: String(form.get("minutes") ?? ""),
    start: String(form.get("start") ?? ""),
  });

  try {
    const result = await api<{ bookingId?: string; clientSecret?: string; publishableKey?: string }>(
      request,
      `/api/v1/checkout?${query}`,
      {
        method: "POST",
        body: JSON.stringify({
          name: String(form.get("name") ?? ""),
          email: String(form.get("email") ?? ""),
          phone: String(form.get("phone") ?? ""),
          address: String(form.get("address") ?? ""),
        }),
      },
    );

    // Credit covered it: no card form for $0.00.
    if (result.bookingId) {
      throw redirect(`/booking/success?booking=${result.bookingId}`);
    }
    return result;
  } catch (e) {
    if (e instanceof Response && e.status >= 300 && e.status < 400) throw e;
    const error = e instanceof Response ? await e.text() : "Something went wrong.";
    return { error };
  }
}
