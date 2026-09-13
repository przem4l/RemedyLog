import { can } from "../rbac";
import type { MetricCell } from "../tickets/metrics";
import type { RoleLimit, TechnicianStats } from "../types/api";

export function profileMetrics(
  stats: TechnicianStats,
  role: string,
  limits: RoleLimit[] | null = null,
): MetricCell[] {
  const cells: MetricCell[] = [
    { label: "Resolved", value: String(stats.resolved_tickets) },
    { label: "Active", value: String(stats.active_tickets) },
  ];

  if (!can(role, "junior")) {
    cells.push({ label: "Capacity", value: "—", tone: "muted" });
    return cells;
  }

  const limit = limits?.find((item) => item.role_name === role)?.max_concurrent_tickets;
  if (limit == null) {
    cells.push({ label: "Capacity", value: "—", tone: "muted" });
    return cells;
  }

  const remaining = Math.max(0, limit - stats.active_tickets);
  cells.push({
    label: "Capacity",
    value: `${remaining}/${limit}`,
    tone: remaining === 0 ? "danger" : "default",
  });
  return cells;
}
