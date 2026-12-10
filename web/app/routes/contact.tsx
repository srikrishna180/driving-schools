import type { Route } from "./+types/contact";
import { Form, useNavigation } from "react-router";
import { api } from "~/lib/api.server";
import type { Site } from "~/lib/types";
import { Shell } from "~/components/shell";
import { PageHead, Rows, Cta } from "~/components/page";

const SUBJECTS = [
  "General enquiry",
  "Account enquiry",
  "Reschedule a booking",
  "Cancel a booking",
  "Driving lessons",
  "Driving test package",
];

export function meta({ loaderData }: Route.MetaArgs) {
  const n = loaderData?.site?.name ?? "Drive Academy";
  return [
    { title: `${n} | Contact` },
    { name: "description", content: `Call or email ${n} in Brisbane, or book a lesson online.` },
  ];
}

export async function loader({ request }: Route.LoaderArgs) {
  return { site: await api<Site>(request, "/api/v1/site") };
}

/**
 * The form posts to this action, which forwards to the API.
 *
 * The React site this replaces had a handler that returned success over a
 * TODO and sent nothing — every enquiry was discarded. This one reports
 * what the API actually said.
 */
export async function action({ request }: Route.ActionArgs) {
  const form = await request.formData();
  const payload = {
    name: String(form.get("name") ?? ""),
    email: String(form.get("email") ?? ""),
    phone: String(form.get("phone") ?? ""),
    subject: String(form.get("subject") ?? SUBJECTS[0]),
    message: String(form.get("message") ?? ""),
  };

  try {
    const res = await api<{ sentTo: string }>(request, "/api/v1/contact", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    return { sent: true as const, sentTo: res.sentTo };
  } catch (e) {
    // api() throws a Response carrying the API's own message, which names
    // the field at fault rather than saying "invalid input".
    const message = e instanceof Response ? await e.text() : "Something went wrong.";
    return { sent: false as const, error: message, values: payload };
  }
}

export default function Contact({ loaderData, actionData }: Route.ComponentProps) {
  const { site } = loaderData;
  const nav = useNavigation();
  const sending = nav.state === "submitting";
  const values = actionData && !actionData.sent ? actionData.values : undefined;

  const field =
    "w-full rounded-lg border border-slate-300 px-3.5 py-2.5 text-sm text-slate-900 outline-none focus:border-brand focus:ring-2 focus:ring-brand/20";
  const label = "text-xs font-semibold uppercase tracking-[0.14em] text-slate-500";

  return (
    <Shell site={site}>
      <div className="min-h-screen bg-[#f5f7fb]">
        <div className="mx-auto grid max-w-6xl gap-10 px-4 py-10 sm:px-6 lg:grid-cols-2 lg:items-start">
          <div>
            <PageHead
              kicker="Contact"
              title="Get in touch"
              lede="Questions about lessons, packages or a booking? Send us a message and we'll come back to you. To book a lesson, the calendar is quicker."
            />
            <div className="mt-6">
              <Rows
                items={[
                  { label: "Phone", value: <a className="font-semibold text-brand" href={`tel:${site.phoneDigits}`}>{site.phone}</a> },
                  { label: "Email", value: <a className="text-brand" href={`mailto:${site.email}`}>{site.email}</a> },
                  { label: "Hours", value: "7:00am to 4:00pm, 7 days" },
                ]}
              />
            </div>
            <div className="mt-6"><Cta href="/book">Book a lesson</Cta></div>
          </div>

          <div className="rounded-3xl border border-slate-200 bg-white p-6 shadow-lg sm:p-8">
            {actionData?.sent ? (
              <>
                <h2 className="text-xl font-bold text-slate-900">Thanks — message sent</h2>
                <p className="mt-3 text-sm leading-relaxed text-slate-600">
                  We've got your message and will reply to{" "}
                  <span className="font-semibold text-slate-900">{actionData.sentTo}</span> shortly.
                </p>
              </>
            ) : (
              <>
                <h2 className="text-xl font-bold text-slate-900">Send a message</h2>
                {actionData?.error && (
                  <p className="mt-3 rounded-lg bg-red-50 px-4 py-3 text-sm font-medium text-red-700" role="alert">
                    {actionData.error}
                  </p>
                )}
                {/* Keeps what was typed on a rejection, so a mistyped
                    address does not cost the whole message. */}
                <Form method="post" className="mt-5 grid gap-4">
                  <label className="grid gap-1.5">
                    <span className={label}>Name</span>
                    <input name="name" required autoComplete="name" defaultValue={values?.name} className={field} />
                  </label>
                  <label className="grid gap-1.5">
                    <span className={label}>Email</span>
                    <input name="email" type="email" required autoComplete="email" defaultValue={values?.email} className={field} />
                  </label>
                  <label className="grid gap-1.5">
                    <span className={label}>Phone</span>
                    <input name="phone" type="tel" autoComplete="tel" defaultValue={values?.phone} className={field} />
                  </label>
                  <label className="grid gap-1.5">
                    <span className={label}>Subject</span>
                    <select name="subject" defaultValue={values?.subject} className={field}>
                      {SUBJECTS.map((s) => <option key={s}>{s}</option>)}
                    </select>
                  </label>
                  <label className="grid gap-1.5">
                    <span className={label}>Message</span>
                    <textarea name="message" rows={5} required defaultValue={values?.message} className={field} />
                  </label>
                  <button
                    type="submit"
                    disabled={sending}
                    className="mt-1 inline-flex items-center justify-center rounded-full bg-brand px-8 py-3.5 text-sm font-bold uppercase tracking-[0.18em] text-white shadow-lg hover:bg-brand-lift disabled:opacity-60"
                  >
                    {sending ? "Sending…" : "Send message"}
                  </button>
                </Form>
              </>
            )}
          </div>
        </div>
      </div>
    </Shell>
  );
}
