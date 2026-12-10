import { redirect } from "react-router";
import { api } from "~/lib/api.server";
import type { Viewer } from "~/lib/types";

/**
 * Resolve the signed-in staff member, or send them somewhere they belong.
 *
 * A customer who reaches a staff URL lands on their own bookings — not on
 * a "you were removed from the team" page, which is what the Go app used
 * to do and which is alarming and untrue for somebody who was never staff.
 */
export async function requireStaff(request: Request, path: string) {
  const viewer = await api<Viewer>(request, "/api/v1/viewer");
  if (!viewer.signedIn) throw redirect(`/login?returnTo=${encodeURIComponent(path)}`);
  if (viewer.role === "customer") throw redirect("/my-bookings");
  return viewer;
}
