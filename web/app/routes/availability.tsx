import type { Route } from "./+types/availability";
import { api } from "~/lib/api.server";
import { requireStaff } from "~/lib/staff.server";
import { StaffShell } from "~/components/staff-shell";
import { Managed } from "~/components/managed";

export function meta() {
  return [{ title: "Your hours" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await requireStaff(request, "/availability");
  return { viewer, data: await api<any>(request, "/api/v1/staff/availability") };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { viewer, data } = loaderData;
  return (
    <StaffShell
      staff={{ name: viewer.name ?? "", role: viewer.role ?? "", isOwner: viewer.role === "owner" }}
      current="availability"
    >
      <Managed title="Your hours" screen="availability" data={data} />
    </StaffShell>
  );
}
