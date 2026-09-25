import type { TicketActionId } from "./actions";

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
