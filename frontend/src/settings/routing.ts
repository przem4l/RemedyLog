import { can } from "../rbac";
import type { RoutingRule, User } from "../types/api";
import { formatPerson } from "../users/display";
import type { UserRoleFilter } from "./users";

export function routingAssignees(users: User[]): User[] {
  return users.filter((user) => can(user.role, "junior"));
}

export function routingAssigneeLabel(users: User[], assignedTo: string): string {
  return formatPerson(assignedTo, users);
}

export function routingRuleCopy(rule: RoutingRule): string {
  return rule.subcategory ? `${rule.category}/${rule.subcategory}` : rule.category;
}

function includesQuery(value: string, query: string): boolean {
  return value.toLowerCase().includes(query);
}

export function filterRoutingRules(
  rules: RoutingRule[],
  users: User[],
  emailQuery: string,
  categoryQuery: string,
  subcategoryQuery: string,
  role: UserRoleFilter,
): RoutingRule[] {
  const email = emailQuery.trim().toLowerCase();
  const category = categoryQuery.trim().toLowerCase();
  const subcategory = subcategoryQuery.trim().toLowerCase();
  return rules.filter((rule) => {
    const assignee = users.find((user) => user.id === rule.assigned_to);
    if (role !== "all" && assignee?.role !== role) {
      return false;
    }
    const assigneeEmail = assignee?.email ?? "";
    const assigneeLabel = routingAssigneeLabel(users, rule.assigned_to);
    if (email && !includesQuery(assigneeLabel, email) && !includesQuery(assigneeEmail, email)) {
      return false;
    }
    if (category && rule.category !== categoryQuery.trim()) {
      return false;
    }
    if (subcategory && (rule.subcategory ?? "") !== subcategoryQuery.trim()) {
      return false;
    }
    return true;
  });
}
