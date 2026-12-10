import type { Route } from "./+types/login";
import { Form, redirect, useNavigation } from "react-router";
import { API_ORIGIN } from "~/lib/api.server";

export function meta() {
  return [{ title: "Log in" }, { name: "robots", content: "noindex" }];
}

/** Where to land, restricted to this site. An open redirect here would
 *  make the sign-in form a way to bounce people somewhere else. */
function safeReturnTo(value: string | null): string {
  if (!value || !value.startsWith("/") || value.startsWith("//")) return "/my-bookings";
  return value;
}

export async function loader({ request }: Route.LoaderArgs) {
  return { returnTo: safeReturnTo(new URL(request.url).searchParams.get("returnTo")) };
}

export async function action({ request }: Route.ActionArgs) {
  const form = await request.formData();
  const returnTo = safeReturnTo(String(form.get("returnTo") ?? ""));

  const res = await fetch(`${API_ORIGIN}/api/v1/login`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      email: String(form.get("email") ?? ""),
      password: String(form.get("password") ?? ""),
    }),
  });

  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    return { error: body.error ?? "That email or password isn't right." };
  }

  const { role } = (await res.json()) as { role: string };

  // The API set the session cookie on its own response; it has to be
  // forwarded or the session lands on a host nobody visits.
  const headers = new Headers();
  for (const c of res.headers.getSetCookie?.() ?? []) headers.append("set-cookie", c);

  // Staff and customers have different homes. Sending everyone to the
  // same one means half of them bounce on the next request.
  const home = role === "customer" ? returnTo : "/dashboard";
  throw redirect(home, { headers });
}

export default function Login({ loaderData, actionData }: Route.ComponentProps) {
  const nav = useNavigation();
  const busy = nav.state === "submitting";
  const field =
    "w-full rounded-lg border border-line bg-surface px-3 py-2.5 text-sm text-ink outline-none focus:border-accent";

  return (
    <div className="flex min-h-screen items-center justify-center bg-ground px-4 py-10 font-sans text-ink">
      <div className="grid w-full max-w-sm gap-4">
        <a href="/" className="flex items-center justify-center gap-2.5 no-underline">
          <span className="grid h-9 w-9 place-items-center rounded-[10px] bg-brand text-sm font-bold text-white">
            DA
          </span>
          <span className="font-head text-[15px] font-bold text-ink">Drive Academy</span>
        </a>

        <div className="rounded-xl border border-line bg-surface p-6">
          <h1 className="font-head text-xl font-bold tracking-tight">Log in</h1>
          <p className="mt-1 text-sm text-ink-2">Learners and instructors use the same door.</p>

          <Form method="post" className="mt-5 grid gap-4">
            <input type="hidden" name="returnTo" value={loaderData.returnTo} />
            {actionData?.error && (
              <p className="rounded-lg border border-crit/20 bg-crit-soft px-3 py-2 text-sm text-crit" role="alert">
                {actionData.error}
              </p>
            )}
            <label className="grid gap-1.5">
              <span className="text-[11px] font-semibold uppercase tracking-[0.07em] text-ink-3">Email</span>
              <input name="email" type="email" required autoComplete="email" autoFocus className={field} />
            </label>
            <label className="grid gap-1.5">
              <span className="text-[11px] font-semibold uppercase tracking-[0.07em] text-ink-3">Password</span>
              <input name="password" type="password" required autoComplete="current-password" className={field} />
            </label>
            <button
              type="submit"
              disabled={busy}
              className="w-full rounded-lg bg-accent py-2.5 text-[13px] font-semibold text-on-accent hover:brightness-110 disabled:opacity-60"
            >
              {busy ? "Signing in…" : "Log in"}
            </button>
          </Form>
        </div>

        <p className="text-center text-xs text-ink-3">
          <a className="text-ink-2 hover:text-ink" href="/">&larr; Back to Drive Academy</a>
        </p>
      </div>
    </div>
  );
}
