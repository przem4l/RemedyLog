import { can } from "../rbac";
import { routingAssigneeLabel } from "./routing";
import type { User, VIPRouting } from "../types/api";
import type { UserRoleFilter } from "./users";

export function vipClients(users: User[]): User[] {
  return users.filter((user) => !can(user.role, "junior"));
}

export function vipLine(route: VIPRouting, users: User[]): string {
  return `${routingAssigneeLabel(users, route.client_id)} → ${routingAssigneeLabel(users, route.technician_id)}`;
}

export function filterVipRoutings(
  routes: VIPRouting[],
  users: User[],
  clientEmailQuery: string,
  technicianEmailQuery: string,
  role: UserRoleFilter,
): VIPRouting[] {
  const clientEmail = clientEmailQuery.trim().toLowerCase();
  const technicianEmail = technicianEmailQuery.trim().toLowerCase();
  return routes.filter((route) => {
    const client = users.find((user) => user.id === route.client_id);
    const technician = users.find((user) => user.id === route.technician_id);
    if (role !== "all" && client?.role !== role && technician?.role !== role) {
      return false;
    }
    if (
      clientEmail &&
      !routingAssigneeLabel(users, route.client_id).toLowerCase().includes(clientEmail) &&
      !(client?.email ?? "").toLowerCase().includes(clientEmail)
    ) {
      return false;
    }
    if (
      technicianEmail &&
      !routingAssigneeLabel(users, route.technician_id).toLowerCase().includes(technicianEmail) &&
      !(technician?.email ?? "").toLowerCase().includes(technicianEmail)
    ) {
      return false;
    }
    return true;
  });
}
