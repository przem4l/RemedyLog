import { describe, expect, it } from "vitest";

import { formatAuditAction } from "../src/tickets/audit";

describe("audit labels", () => {
  it("title-cases API action codes", () => {
    expect(formatAuditAction("TICKET_RESOLVED")).toBe("Ticket Resolved");
    expect(formatAuditAction("TICKET_HANDOVER_ACCEPTED")).toBe("Ticket Handover Accepted");
  });
});
