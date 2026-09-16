import type { User } from "../types/api";

export const userRoles = ["client", "junior", "mid", "senior", "admin"] as const;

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
