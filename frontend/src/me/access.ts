import { can } from "../rbac";

export function canViewTechnician(viewer: { id: string; role: string }, targetId: string): boolean {
  return viewer.id === targetId || can(viewer.role, "senior");
}

export function myTicketsPath(role: string): string {
  return can(role, "junior") ? "/?filter=mine" : "/";
}

export function recentTicketsFilter(role: string): {
  assigned?: "me";
  sort: "updated";
} {
  if (can(role, "junior")) {
    return { assigned: "me", sort: "updated" };
  }
  return { sort: "updated" };
}
