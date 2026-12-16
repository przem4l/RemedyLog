import { ApiError } from "../api/client";
import type { Ticket } from "../types/api";
import { canTrashTicket, hasTrashableTicket } from "./access";

export type BulkTicketResult = {
  ok: string[];
  denied: string[];
  failed: string[];
};

export async function runBulkTicketCalls(
  ids: string[],
  call: (id: string) => Promise<unknown>,
): Promise<BulkTicketResult> {
  const ok: string[] = [];
  const denied: string[] = [];
  const failed: string[] = [];
  for (const id of ids) {
    try {
      await call(id);
      ok.push(id);
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        denied.push(id);
      } else {
        failed.push(id);
      }
    }
  }
  return { ok, denied, failed };
}

export function bulkActionFlash(
  action: "delete" | "restore" | "delete_forever",
  result: Pick<BulkTicketResult, "ok" | "denied" | "failed">,
): string {
  const n = result.ok.length;
  const noun = n === 1 ? "ticket" : "tickets";
  let text =
    action === "delete"
      ? `Moved ${n} ${noun} to trash.`
      : action === "restore"
        ? `Restored ${n} ${noun}.`
        : `Permanently deleted ${n} ${noun}.`;
  if (result.denied.length) {
    text += ` ${result.denied.length} denied.`;
  }
  if (result.failed.length) {
    text += ` ${result.failed.length} failed.`;
  }
  return text;
}

export function pruneSelected(selected: string[], visibleIds: string[]): string[] {
  const visible = new Set(visibleIds);
  return selected.filter((id) => visible.has(id));
}

export async function runConfirmedBulkCalls(
  confirmed: boolean,
  ids: string[],
  call: (id: string) => Promise<unknown>,
): Promise<BulkTicketResult | null> {
  if (!confirmed || ids.length === 0) {
    return null;
  }
  return runBulkTicketCalls(ids, call);
}

export function dropBulkSuccess<T extends { id: string }>(items: T[], okIds: string[]): T[] {
  const done = new Set(okIds);
  return items.filter((item) => !done.has(item.id));
}

type Viewer = { id: string; role: string };

/** Queue rows the viewer may pick for bulk trash (owner or senior+; the API still guards each call). */
export function trashableTicketIds(tickets: readonly Ticket[], viewer: Viewer): string[] {
  return tickets.filter((ticket) => canTrashTicket(ticket, viewer)).map((ticket) => ticket.id);
}

export type BulkSettlement<T> = {
  remaining: T[];
  endPicking: boolean;
};

/** After queue bulk trash: drop moved rows; leave picking mode once nothing trashable remains. */
export function settleQueueBulkTrash(
  tickets: Ticket[],
  okIds: string[],
  viewer: Viewer,
): BulkSettlement<Ticket> {
  const remaining = dropBulkSuccess(tickets, okIds);
  return { remaining, endPicking: !hasTrashableTicket(remaining, viewer) };
}

/** After trash bulk restore/delete: drop handled rows; leave picking mode once the list is empty. */
export function settleTrashBulk<T extends { id: string }>(
  tickets: T[],
  okIds: string[],
): BulkSettlement<T> {
  const remaining = dropBulkSuccess(tickets, okIds);
  return { remaining, endPicking: remaining.length === 0 };
}
