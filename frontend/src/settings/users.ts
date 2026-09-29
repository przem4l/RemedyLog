import { technicianQueuePath } from "../me/access";
import { can } from "../rbac";
import { shortId } from "../tickets/format";
import type { User } from "../types/api";

export function userAccountPath(id: string): string {
  return `/account/${encodeURIComponent(id)}`;
}

export function userTicketsPath(role: string, id: string): string {
  if (can(role, "junior")) {
    return technicianQueuePath(id);
  }
  return `/?user_id=${encodeURIComponent(id)}`;
}

export const userRoles = ["client", "junior", "mid", "senior", "admin"] as const;

export type UserRoleFilter = "all" | (typeof userRoles)[number];

export function filterUsers(
  users: User[],
  emailQuery: string,
  idQuery: string,
  role: UserRoleFilter,
): User[] {
  const email = emailQuery.trim().toLowerCase();
  const id = idQuery.trim().toLowerCase();
  return users.filter((user) => {
    if (role !== "all" && user.role !== role) {
      return false;
    }
    if (email && !user.email.toLowerCase().includes(email)) {
      return false;
    }
    if (id && !user.id.toLowerCase().includes(id) && !shortId(user.id).toLowerCase().includes(id)) {
      return false;
    }
    return true;
  });
}

export function insertUserByEmail(users: User[], next: User): User[] {
  const without = users.filter((user) => user.id !== next.id);
  const index = without.findIndex(
    (user) => user.email.localeCompare(next.email, undefined, { sensitivity: "base" }) > 0,
  );
  if (index === -1) {
    return [...without, next];
  }
  return [...without.slice(0, index), next, ...without.slice(index)];
}
