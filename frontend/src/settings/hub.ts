import { formatRole } from "../rbac";
import type { GlobalSetting, RoleLimit, SLASetting } from "../types/api";
import { hourValues } from "./hours";
import { orderedRoleLimits } from "./limits";
import { orderedSlaHours } from "./sla";

export const hubLoadError = "Couldn't load";

export function slaHubLine(settings: SLASetting[]): string {
  return orderedSlaHours(settings)
    .map((item) => `${item.priority} ${item.hours >= 1 ? `${item.hours}h` : "—"}`)
    .join(" · ");
}

export function hoursHubLine(settings: GlobalSetting[]): string {
  const values = hourValues(settings);
  const start = values.business_hours_start.trim() || "—";
  const end = values.business_hours_end.trim() || "—";
  const zone = values.business_timezone.trim() || "—";
  return `${start}–${end} · ${zone}`;
}

export function limitsHubLine(limits: RoleLimit[]): string {
  const ordered = orderedRoleLimits(limits);
  return ["junior", "mid", "senior"]
    .map(
      (role) => `${formatRole(role)} ${ordered.find((item) => item.role === role)?.limit || "—"}`,
    )
    .join(" · ");
}

export function countHubLine(count: number, noun: string): string {
  return `${count} ${noun}`;
}
