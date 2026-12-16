import { describe, expect, it } from "vitest";

import { confirmActionCopy, ticketActions } from "../src/tickets/actions";
import type { Ticket } from "../src/types/api";

function ticket(overrides: Partial<Ticket> = {}): Ticket {
  return {
    id: "t1",
    created_at: "",
    updated_at: "",
    title: "x",
    description: "",
    status: "Open",
    user_id: "client-1",
    category: "Hardware",
    subcategory: null,
    priority: "Low",
    is_suspended: false,
    ...overrides,
  };
}

describe("ticketActions", () => {
  it("lets junior assign an unassigned open ticket", () => {
    const { primary, overflow } = ticketActions(ticket(), { id: "junior-1", role: "junior" });
    expect(primary).toBeNull();
    expect(overflow.map((action) => action.id)).toEqual(["assign"]);
  });

  it("puts Resolve first for the assignee and keeps suspend/unassign in overflow", () => {
    const { primary, overflow } = ticketActions(ticket({ assigned_to: "junior-1" }), {
      id: "junior-1",
      role: "junior",
    });
    expect(primary).toEqual({ id: "resolve", label: "Resolve" });
    expect(overflow.map((action) => action.id)).toEqual(["unassign", "suspend", "handover"]);
  });

  it("offers handover only to the assignee of an active ticket", () => {
    const mine = ticket({ assigned_to: "junior-1" });
    expect(
      ticketActions(mine, { id: "junior-1", role: "junior" }).overflow.map((a) => a.id),
    ).toContain("handover");
    expect(
      ticketActions(ticket({ assigned_to: "junior-1", is_suspended: true }), {
        id: "junior-1",
        role: "junior",
      }).overflow.map((action) => action.id),
    ).not.toContain("handover");
    expect(
      ticketActions(mine, { id: "senior-1", role: "senior" }).overflow.map((action) => action.id),
    ).not.toContain("handover");
  });

  it("never offers Resolve or Handover to a non-staff assignee", () => {
    // A ticket can still name a user demoted to client; the API answers 403
    // for both actions (RequireRole junior).
    const ids = ticketActions(ticket({ assigned_to: "client-2" }), {
      id: "client-2",
      role: "client",
    });
    const all = [ids.primary, ...ids.overflow].map((action) => action?.id);
    expect(all).not.toContain("resolve");
    expect(all).not.toContain("handover");
  });

  it("offers Approve only to the owner of a Solved ticket", () => {
    const solved = ticket({ status: "Solved", assigned_to: "junior-1" });
    const owner = ticketActions(solved, { id: "client-1", role: "client" });
    expect(owner.primary).toEqual({
      id: "client_approve",
      label: "Approve",
    });
    expect(owner.overflow.map((action) => action.id)).toEqual(["delete"]);
    expect(ticketActions(solved, { id: "junior-1", role: "junior" }).primary).toBeNull();
  });

  it("offers Force assign to seniors on active tickets", () => {
    const open = ticket({ assigned_to: "junior-1" });
    expect(
      ticketActions(open, { id: "senior-1", role: "senior" }).overflow.map((action) => action.id),
    ).toContain("force_assign");
    expect(
      ticketActions(ticket({ status: "Closed" }), { id: "senior-1", role: "senior" }).overflow.map(
        (action) => action.id,
      ),
    ).not.toContain("force_assign");
    expect(
      ticketActions(open, { id: "junior-1", role: "junior" }).overflow.map((action) => action.id),
    ).not.toContain("force_assign");
  });

  it("pluralizes bulk confirm copy by count", () => {
    expect(confirmActionCopy("delete", 8)).toBe(
      "Move 8 tickets to trash? They will be kept for 30 days.",
    );
    expect(confirmActionCopy("restore", 2)).toBe("Restore 2 tickets from trash?");
    expect(confirmActionCopy("delete_forever", 1)).toBe(
      "Permanently delete 1 ticket? This cannot be undone.",
    );
  });

  it("lets senior close a Client Approved ticket", () => {
    const { primary, overflow } = ticketActions(ticket({ status: "Client Approved" }), {
      id: "senior-1",
      role: "senior",
    });
    expect(primary).toEqual({ id: "close", label: "Close" });
    expect(overflow.map((action) => action.id)).toEqual(["delete"]);
  });

  it("lets the creator or senior delete a ticket", () => {
    const open = ticket();
    expect(
      ticketActions(open, { id: "client-1", role: "client" }).overflow.map((action) => action.id),
    ).toEqual(["delete"]);
    expect(
      ticketActions(open, { id: "senior-1", role: "senior" }).overflow.map((action) => action.id),
    ).toContain("delete");
    expect(
      ticketActions(open, { id: "junior-1", role: "junior" }).overflow.map((action) => action.id),
    ).not.toContain("delete");
  });

  it("offers restore and delete forever for trashed tickets", () => {
    const trashed = ticket({ deleted_at: "2026-09-01T00:00:00Z" });
    const owner = ticketActions(trashed, { id: "client-1", role: "client" });
    expect(owner.primary).toEqual({ id: "restore", label: "Restore" });
    expect(owner.overflow.map((action) => action.id)).toEqual(["delete_forever"]);
    expect(ticketActions(trashed, { id: "junior-1", role: "junior" }).primary).toBeNull();
  });
});
