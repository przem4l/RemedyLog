import { describe, expect, it, vi } from "vitest";

import { ticketActions } from "../src/tickets/actions";
import { dropTicket, runTrashListAction, trashListFlash } from "../src/tickets/trash";
import type { Ticket } from "../src/types/api";

function ticket(overrides: Partial<Ticket> = {}): Ticket {
  return {
    id: "t1",
    created_at: "",
    updated_at: "",
    title: "jam",
    description: "",
    status: "Open",
    user_id: "client-1",
    category: "Hardware",
    subcategory: "Printer",
    priority: "Low",
    is_suspended: false,
    deleted_at: "2026-09-01T00:00:00Z",
    purge_at: "2026-10-01T00:00:00Z",
    ...overrides,
  };
}

describe("trash list actions", () => {
  it("offers restore and delete forever on a trashed row", () => {
    const actions = ticketActions(ticket(), { id: "client-1", role: "client" });
    expect(actions.primary).toEqual({ id: "restore", label: "Restore" });
    expect(actions.overflow.map((action) => action.id)).toEqual(["delete_forever"]);
  });

  it("drops the ticket after restore or delete forever", () => {
    const rows = [ticket({ id: "keep" }), ticket({ id: "gone" })];
    expect(dropTicket(rows, "gone").map((item) => item.id)).toEqual(["keep"]);
  });

  it("restores then reports the list flash", async () => {
    const restoreTicket = vi.fn().mockResolvedValue(ticket({ deleted_at: undefined }));
    const deleteForever = vi.fn();
    await expect(
      runTrashListAction({
        action: "restore",
        ticketId: "t1",
        restoreTicket,
        deleteForever,
      }),
    ).resolves.toEqual({ done: true, flash: trashListFlash("restore") });
    expect(restoreTicket).toHaveBeenCalledWith("t1");
    expect(deleteForever).not.toHaveBeenCalled();
  });

  it("permanently deletes then reports the list flash", async () => {
    const restoreTicket = vi.fn();
    const deleteForever = vi.fn().mockResolvedValue(undefined);
    await expect(
      runTrashListAction({
        action: "delete_forever",
        ticketId: "t1",
        restoreTicket,
        deleteForever,
      }),
    ).resolves.toEqual({ done: true, flash: trashListFlash("delete_forever") });
    expect(deleteForever).toHaveBeenCalledWith("t1");
    expect(restoreTicket).not.toHaveBeenCalled();
  });

  it("does not call trash APIs for other actions", async () => {
    const restoreTicket = vi.fn();
    const deleteForever = vi.fn();
    await expect(
      runTrashListAction({
        action: "delete",
        ticketId: "t1",
        restoreTicket,
        deleteForever,
      }),
    ).resolves.toEqual({ done: false, flash: "" });
    expect(restoreTicket).not.toHaveBeenCalled();
    expect(deleteForever).not.toHaveBeenCalled();
  });
});
