import { capacityIsUncapped, capacityLoadLabel } from "../analytics/overview";
import { can } from "../rbac";
import type { MetricCell } from "../tickets/metrics";
import type { RoleLimit, TechnicianStats } from "../types/api";

export function profileMetrics(
  stats: TechnicianStats,
  role: string,
  limits: RoleLimit[] | null = null,
): MetricCell[] {
  const cells: MetricCell[] = [
    {
      label: "Resolved",
      value: String(stats.resolved_tickets),
      hint: "Solved, client approved, or closed.",
    },
    {
      label: "Active",
      value: String(stats.active_tickets),
      hint: "Still assigned, including paused.",
    },
  ];

  if (!can(role, "junior")) {
    cells.push({
      label: "Capacity",
      value: "—",
      hint: "Clients have no concurrent limit.",
      tone: "muted",
    });
    return cells;
  }

  const limit = limits?.find((item) => item.role_name === role)?.max_concurrent_tickets;
  if (limit == null) {
    cells.push({
      label: "Capacity",
      value: "—",
      hint: "Role limit is not loaded.",
      tone: "muted",
    });
    return cells;
  }

  const full = !capacityIsUncapped(limit) && stats.active_tickets >= limit;
  cells.push({
    label: "Capacity",
    value: capacityLoadLabel(stats.active_tickets, limit),
    hint: "Active tickets against the role limit.",
    tone: full ? "danger" : "default",
  });
  return cells;
}
