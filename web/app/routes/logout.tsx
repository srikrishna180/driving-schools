import type { Route } from "./+types/logout";
import { redirect } from "react-router";
import { API_ORIGIN } from "~/lib/api.server";

/** POST only: a GET that signs you out can be triggered by an image tag
 *  on someone else's page. */
export async function action({ request }: Route.ActionArgs) {
  const res = await fetch(`${API_ORIGIN}/api/v1/logout`, {
    method: "POST",
    headers: { cookie: request.headers.get("cookie") ?? "" },
  });

  // The API clears the cookie on its response; forward that so the
  // browser's copy actually goes.
  const headers = new Headers();
  for (const c of res.headers.getSetCookie?.() ?? []) headers.append("set-cookie", c);
  throw redirect("/", { headers });
}

export async function loader() {
  throw redirect("/");
}
