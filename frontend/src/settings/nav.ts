import { can, type DockItem } from "../rbac";

export function settingsItems(role: string): DockItem[] {
  if (!can(role, "senior")) {
    return [];
  }
  const items: DockItem[] = [
    { id: "sla", to: "/settings/sla", label: "SLA" },
    { id: "hours", to: "/settings/hours", label: "Hours" },
    { id: "routing", to: "/settings/routing", label: "Routing" },
    { id: "limits", to: "/settings/limits", label: "Limits" },
  ];
  if (can(role, "admin")) {
    items.push({ id: "vip", to: "/settings/vip", label: "VIP" });
    items.push({ id: "users", to: "/settings/users", label: "Users" });
  }
  return items;
}
