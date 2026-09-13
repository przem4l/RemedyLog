import { can } from "../rbac";
import { shortId } from "../tickets/format";
import type { RoutingRule, User } from "../types/api";

export function routingAssignees(users: User[]): User[] {
  return users.filter((user) => can(user.role, "junior"));
}

export function routingAssigneeLabel(users: User[], assignedTo: string): string {
  return users.find((user) => user.id === assignedTo)?.email ?? shortId(assignedTo);
}

export function routingRuleCopy(rule: RoutingRule): string {
  return rule.subcategory ? `${rule.category}/${rule.subcategory}` : rule.category;
}
