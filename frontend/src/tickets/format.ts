import type { Ticket } from "../types/api";

export function statusProgress(status: string): string {
  switch (status) {
    case "Closed":
      return "3/3";
    case "Client Approved":
    case "Solved":
      return "2/3";
    default:
      return "1/3";
  }
}

export function slaKind(ticket: Ticket, now = new Date()): "muted" | "accent" | "danger" {
  if (ticket.is_suspended || !ticket.sla_deadline) {
    return "muted";
  }
  if (new Date(ticket.sla_deadline).getTime() <= now.getTime()) {
    return "danger";
  }
  return "accent";
}

export function formatSlaLabel(ticket: Ticket, now = new Date()): string {
  if (ticket.is_suspended) {
    return "Paused";
  }
  if (!ticket.sla_deadline) {
    return "";
  }

  const remainingMs = new Date(ticket.sla_deadline).getTime() - now.getTime();
  if (remainingMs <= 0) {
    return "BREACHED";
  }

  const minutes = Math.floor(remainingMs / 60_000);
  if (minutes < 1) {
    return "<1m left";
  }
  if (minutes < 60) {
    return `${minutes}m left`;
  }

  const hours = Math.floor(minutes / 60);
  if (hours < 48) {
    return `${hours}h left`;
  }

  return `${Math.floor(hours / 24)}d left`;
}

export function formatTicketMeta(ticket: Ticket, now = new Date()): string {
  const category = ticket.subcategory
    ? `${ticket.category}/${ticket.subcategory}`
    : ticket.category;
  return [ticket.priority, category, formatSlaLabel(ticket, now), statusProgress(ticket.status)]
    .filter((part) => part.length > 0)
    .join(" · ");
}
