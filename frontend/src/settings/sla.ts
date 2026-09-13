import type { SLASetting } from "../types/api";

export const slaPriorities = ["Critical", "High", "Medium", "Low"] as const;

export type SlaHours = { priority: string; hours: number };

export function orderedSlaHours(settings: SLASetting[]): SlaHours[] {
  return slaPriorities.map((priority) => ({
    priority,
    hours: settings.find((item) => item.priority_level === priority)?.deadline_hours ?? 0,
  }));
}

export function slaHourChanges(saved: SlaHours[], next: Record<string, string>): SlaHours[] {
  return slaPriorities.flatMap((priority) => {
    const hours = Number(next[priority]);
    const previous = saved.find((item) => item.priority === priority)?.hours;
    if (!Number.isInteger(hours) || hours < 1 || hours === previous) {
      return [];
    }
    return [{ priority, hours }];
  });
}
