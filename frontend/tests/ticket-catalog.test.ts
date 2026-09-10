import { describe, expect, it } from "vitest";

import { subcategoriesFor, ticketCatalog, ticketCategoryNames } from "../src/tickets/catalog";

describe("ticket catalog", () => {
  it("matches the ML category tree plus Other", () => {
    expect(ticketCategoryNames).toEqual(["Hardware", "Software", "Network", "Other"]);
    expect(ticketCatalog.Hardware).toContain("Printer");
    expect(ticketCatalog.Software).toContain("Active Directory");
    expect(ticketCatalog.Network).toContain("Wifi");
  });

  it("has no subcategories for Other", () => {
    expect(subcategoriesFor("Other")).toEqual([]);
    expect(subcategoriesFor("Hardware").length).toBeGreaterThan(0);
  });
});
