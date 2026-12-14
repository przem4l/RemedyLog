import { describe, expect, it } from "vitest";

import { formatAuditAction } from "../src/tickets/audit";

describe("audit labels", () => {
  it("title-cases API action codes", () => {
    expect(formatAuditAction("TICKET_RESOLVED")).toBe("Ticket Resolved");
    expect(formatAuditAction("COMMENT_ADDED")).toBe("Comment Added");
    expect(formatAuditAction("TICKET_HANDOVER_ACCEPTED")).toBe("Ticket Handover Accepted");
    expect(formatAuditAction("TICKET_HANDOVER_REQUESTED")).toBe("Ticket Handover Requested");
    expect(formatAuditAction("AUTO_ROUTED")).toBe("Auto Routed");
  });
});
