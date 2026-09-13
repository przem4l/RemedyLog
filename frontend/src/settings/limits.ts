import type { RoleLimit } from "../types/api";

export const limitRoles = ["junior", "mid", "senior", "admin"] as const;

export type RoleCap = { role: string; limit: number };

export function orderedRoleLimits(limits: RoleLimit[]): RoleCap[] {
  return limitRoles.map((role) => ({
    role,
    limit: limits.find((item) => item.role_name === role)?.max_concurrent_tickets ?? 0,
  }));
}

export function roleLimitChanges(saved: RoleCap[], next: Record<string, string>): RoleCap[] {
  return limitRoles.flatMap((role) => {
    const limit = Number(next[role]);
    const previous = saved.find((item) => item.role === role)?.limit;
    if (!Number.isInteger(limit) || limit < 1 || limit === previous) {
      return [];
    }
    return [{ role, limit }];
  });
}
