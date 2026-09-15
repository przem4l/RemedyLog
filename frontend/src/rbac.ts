export const roleLevel = {
  client: 10,
  junior: 20,
  mid: 30,
  senior: 40,
  admin: 50,
} as const;

export type Role = keyof typeof roleLevel;

export type DockItem = {
  id: string;
  to: string;
  label: string;
};

export function getRoleLevel(role: string): number {
  if (role in roleLevel) {
    return roleLevel[role as Role];
  }
  return roleLevel.client;
}

export function can(role: string, minRole: Role): boolean {
  return getRoleLevel(role) >= roleLevel[minRole];
}

export function formatRole(role: string): string {
  if (!role) {
    return role;
  }
  return role[0].toUpperCase() + role.slice(1);
}

export function dockItems(role: string): DockItem[] {
  const items: DockItem[] = [
    { id: "home", to: "/", label: "Queue" },
    { id: "new", to: "/tickets/new", label: "New" },
  ];
  if (can(role, "junior")) {
    items.push({ id: "handovers", to: "/handovers", label: "Handovers" });
  }
  if (can(role, "senior")) {
    items.push({ id: "analytics", to: "/analytics", label: "Analytics" });
    items.push({ id: "settings", to: "/settings", label: "Settings" });
  }
  items.push({ id: "trash", to: "/trash", label: "Trash" });
  items.push({ id: "account", to: "/account", label: "Account" });
  return items;
}
