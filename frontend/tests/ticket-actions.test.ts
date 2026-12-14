import { describe, expect, it } from "vitest";

import { confirmActionCopy, ticketActions } from "../src/tickets/actions";
import { ticketActionClass } from "../src/components/TicketActions";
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

  it("has confirm copy for ticket and handover mutations", () => {
    expect(confirmActionCopy("assign")).toBe("Assign this ticket to you?");
    expect(confirmActionCopy("unassign")).toBe("Unassign this ticket?");
    expect(confirmActionCopy("resume")).toBe("Resume this ticket?");
    expect(confirmActionCopy("resolve")).toBe("Resolve this ticket?");
    expect(confirmActionCopy("client_approve")).toBe("Approve this ticket?");
    expect(confirmActionCopy("close")).toBe("Close this ticket?");
    expect(confirmActionCopy("handover")).toBe("Request a handover?");
    expect(confirmActionCopy("force_assign")).toBe("Force-assign this ticket?");
    expect(confirmActionCopy("accept_handover")).toBe("Accept this handover?");
    expect(confirmActionCopy("reject_handover")).toBe("Reject this handover?");
    expect(confirmActionCopy("cancel_handover")).toBe("Cancel this handover?");
    expect(confirmActionCopy("reassign_handover")).toBe("Reassign this handover?");
    expect(confirmActionCopy("update_sla")).toBe("Update SLA deadlines?");
    expect(confirmActionCopy("update_hours")).toBe("Update business hours?");
    expect(confirmActionCopy("create_routing")).toBe("Create this routing rule?");
    expect(confirmActionCopy("delete_routing")).toBe("Delete this routing rule?");
    expect(confirmActionCopy("create_vip")).toBe("Create this VIP route?");
    expect(confirmActionCopy("delete_vip")).toBe("Delete this VIP route?");
    expect(confirmActionCopy("update_limits")).toBe("Update role limits?");
    expect(confirmActionCopy("create_user")).toBe("Create this user?");
    expect(confirmActionCopy("update_role")).toBe("Change this user's role?");
    expect(confirmActionCopy("delete")).toBe(
      "Move this ticket to trash? It will be kept for 30 days.",
    );
    expect(confirmActionCopy("restore")).toBe("Restore this ticket from trash?");
    expect(confirmActionCopy("delete_forever")).toBe(
      "Permanently delete this ticket? This cannot be undone.",
    );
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

describe("ticket action styling", () => {
  it("fills only the primary action; secondary actions stay inline", () => {
    expect(ticketActionClass("resolve", true)).toBe("pill");
    expect(ticketActionClass("handover", false)).toBe("pill pill-inline");
    expect(ticketActionClass("delete", false)).toBe("pill pill-inline pill-danger");
    expect(ticketActionClass("restore", true, true)).toBe("pill pill-inline pill-ok");
    expect(ticketActionClass("delete_forever", true, true)).toBe(
      "pill pill-inline pill-danger pill-solid",
    );
    expect(ticketActionClass("delete_forever", false, true)).toBe(
      "pill pill-inline pill-danger pill-solid",
    );
  });

  it("fills the primary lifecycle action in the compact ticket-page row", () => {
    expect(ticketActionClass("resolve", true, true)).toBe("pill");
    expect(ticketActionClass("client_approve", true, true)).toBe("pill");
    expect(ticketActionClass("close", true, true)).toBe("pill");
    expect(ticketActionClass("unassign", false, true)).toBe("pill pill-inline");
  });
});
