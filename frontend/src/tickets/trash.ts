import type { TicketActionId } from "./actions";
import { ticketCategoryNames, ticketPriorities, ticketStatuses } from "./catalog";
import type { TicketListFilter } from "./metrics";

export type TrashSort = "newest" | "purge" | "priority";

export const trashSorts: { id: TrashSort; label: string }[] = [
  { id: "newest", label: "Newest" },
  { id: "purge", label: "Purge soonest" },
  { id: "priority", label: "Priority" },
];

const trashSortIds: TrashSort[] = ["newest", "purge", "priority"];

export type TrashQuery = {
  q: string;
  sort: TrashSort;
  status: string;
  priority: string;
  category: string;
};

function pickTrashFacet(value: string, allowed: readonly string[]): string {
  return allowed.includes(value) ? value : "";
}

export function parseTrashSearch(params: URLSearchParams): TrashQuery {
  const sort = params.get("sort") ?? "";
  return {
    q: (params.get("q") ?? "").trim(),
    sort: trashSortIds.includes(sort as TrashSort) ? (sort as TrashSort) : "newest",
    status: pickTrashFacet(params.get("status") ?? "", ticketStatuses),
    priority: pickTrashFacet(params.get("priority") ?? "", ticketPriorities),
    category: pickTrashFacet(params.get("category") ?? "", ticketCategoryNames),
  };
}

export function writeTrashSearch(query: TrashQuery): URLSearchParams {
  const params = new URLSearchParams();
  if (query.q) {
    params.set("q", query.q);
  }
  if (query.sort !== "newest") {
    params.set("sort", query.sort);
  }
  if (query.status) {
    params.set("status", query.status);
  }
  if (query.priority) {
    params.set("priority", query.priority);
  }
  if (query.category) {
    params.set("category", query.category);
  }
  return params;
}

export function trashListOptions(query: TrashQuery): TicketListFilter {
  return {
    sort: query.sort,
    status: query.status,
    priority: query.priority,
    category: query.category,
  };
}

export function trashEmptyMessage(
  query: Pick<TrashQuery, "q" | "status" | "priority" | "category">,
): string {
  if (query.q) {
    return "No tickets match this search.";
  }
  if (query.status || query.priority || query.category) {
    return "No tickets match this filter.";
  }
  return "Trash is empty.";
}

export function dropTicket<T extends { id: string }>(items: T[], id: string): T[] {
  return items.filter((item) => item.id !== id);
}

export function trashListFlash(action: "restore" | "delete_forever"): string {
  return action === "restore" ? "Ticket restored." : "Ticket permanently deleted.";
}

export async function runTrashListAction(input: {
  action: TicketActionId;
  ticketId: string;
  restoreTicket: (id: string) => Promise<unknown>;
  deleteForever: (id: string) => Promise<unknown>;
}): Promise<{ done: boolean; flash: string }> {
  if (input.action === "restore") {
    await input.restoreTicket(input.ticketId);
    return { done: true, flash: trashListFlash("restore") };
  }
  if (input.action === "delete_forever") {
    await input.deleteForever(input.ticketId);
    return { done: true, flash: trashListFlash("delete_forever") };
  }
  return { done: false, flash: "" };
}
