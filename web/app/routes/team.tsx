import type { Route } from "./+types/team";
import { api } from "~/lib/api.server";
import { requireStaff } from "~/lib/staff.server";
import { StaffShell } from "~/components/staff-shell";
import { Managed } from "~/components/managed";

export function meta() {
  return [{ title: "Team" }, { name: "robots", content: "noindex" }];
}

export async function loader({ request }: Route.LoaderArgs) {
  const viewer = await requireStaff(request, "/team");
  return { viewer, data: await api<any>(request, "/api/v1/staff/team") };
}

export default function Page({ loaderData }: Route.ComponentProps) {
  const { viewer, data } = loaderData;
  return (
    <StaffShell
      staff={{ name: viewer.name ?? "", role: viewer.role ?? "", isOwner: viewer.role === "owner" }}
      current="team"
    >
      <Managed title="Team" screen="team" data={data} />
    </StaffShell>
  );
}
