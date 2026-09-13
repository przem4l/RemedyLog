import { can } from "../rbac";
import type { User } from "../types/api";

export function handoverTargets(users: User[], myId: string): User[] {
  return users.filter((user) => user.id !== myId && can(user.role, "junior"));
}

export function forceAssignTargets(users: User[], assignedTo?: string): User[] {
  return users.filter(
    (user) => can(user.role, "junior") && (!assignedTo || user.id !== assignedTo),
  );
}
