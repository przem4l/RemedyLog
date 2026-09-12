export function formatAuditAction(action: string): string {
  return action
    .split("_")
    .filter((word) => word.length > 0)
    .map((word) => word.charAt(0) + word.slice(1).toLowerCase())
    .join(" ");
}
