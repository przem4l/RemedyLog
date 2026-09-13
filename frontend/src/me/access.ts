import { can } from "../rbac";

export function canViewTechnician(
  viewer: { id: string; role: string },
  targetId: string,
): boolean {
  return viewer.id === targetId || can(viewer.role, "senior");
}
