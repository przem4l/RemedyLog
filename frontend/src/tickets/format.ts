import type { Ticket } from "../types/api";
import type { MetricCell } from "./metrics";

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

/** Resolved or closed work has no running SLA; the queue "breached" filter skips it too. */
function slaStopped(ticket: Ticket): boolean {
  return (
    ticket.status === "Solved" || ticket.status === "Client Approved" || ticket.status === "Closed"
  );
}

export function slaKind(ticket: Ticket, now = new Date()): "muted" | "accent" | "danger" | "warn" {
  if (slaStopped(ticket)) {
    return "muted";
  }
  if (ticket.is_suspended) {
    return "warn";
  }
  if (!ticket.sla_deadline) {
    return "muted";
  }
  if (new Date(ticket.sla_deadline).getTime() <= now.getTime()) {
    return "danger";
  }
  return "accent";
}

export function formatSlaLabel(ticket: Ticket, now = new Date()): string {
  if (slaStopped(ticket)) {
    return "";
  }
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

export function formatPurgeLabel(ticket: Ticket, now = new Date()): string {
  const at = ticket.purge_at ?? ticket.deleted_at;
  if (!at) {
    return "";
  }
  const remainingMs = new Date(at).getTime() - now.getTime();
  if (Number.isNaN(remainingMs)) {
    return "";
  }
  if (remainingMs <= 0) {
    return "Purge due";
  }
  const days = Math.ceil(remainingMs / 86_400_000);
  return days === 1 ? "1d until purge" : `${days}d until purge`;
}

export function formatTicketMeta(ticket: Ticket, now = new Date()): string {
  const category = ticket.subcategory
    ? `${ticket.category}/${ticket.subcategory}`
    : ticket.category;
  return [ticket.priority, category, formatSlaLabel(ticket, now), statusProgress(ticket.status)]
    .filter((part) => part.length > 0)
    .join(" · ");
}

export function shortId(id: string): string {
  return id.slice(0, 8);
}

export function formatTimestamp(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleString();
}

export function ticketDetailMetrics(ticket: Ticket, now = new Date()): MetricCell[] {
  const sla = formatSlaLabel(ticket, now) || "—";
  const kind = slaKind(ticket, now);
  return [
    { label: "SLA", value: sla, tone: kind },
    { label: "Priority", value: ticket.priority },
    {
      label: "Status",
      value: ticket.is_suspended ? `${ticket.status} · Paused` : ticket.status,
    },
  ];
}
