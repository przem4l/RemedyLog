import { can } from "../rbac";
import { routingAssigneeLabel } from "./routing";
import type { User, VIPRouting } from "../types/api";

export function vipClients(users: User[]): User[] {
  return users.filter((user) => !can(user.role, "junior"));
}

export function vipLine(route: VIPRouting, users: User[]): string {
  return `${routingAssigneeLabel(users, route.client_id)} → ${routingAssigneeLabel(users, route.technician_id)}`;
}
