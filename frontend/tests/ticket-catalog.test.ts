import { describe, expect, it } from "vitest";

import {
  applyCategorySuggestion,
  clipForSuggest,
  matchesSuggestion,
  readyForSuggest,
  subcategoriesFor,
  suggestDebounceMs,
  suggestDescriptionMax,
  ticketCatalog,
  ticketCategoryNames,
  ticketPriorities,
  ticketStatuses,
} from "../src/tickets/catalog";

describe("ticket catalog", () => {
  it("matches the ML category tree plus Other", () => {
    expect(ticketCategoryNames).toEqual(["Hardware", "Software", "Network", "Other"]);
    expect(ticketPriorities).toEqual(["Low", "Medium", "High", "Critical"]);
    expect(ticketStatuses).toEqual(["Open", "Solved", "Client Approved", "Closed"]);
    expect(ticketCatalog.Hardware).toContain("Printer");
    expect(ticketCatalog.Software).toContain("Active Directory");
    expect(ticketCatalog.Network).toContain("Wifi");
  });

  it("has no subcategories for Other", () => {
    expect(subcategoriesFor("Other")).toEqual([]);
    expect(subcategoriesFor("Hardware").length).toBeGreaterThan(0);
  });

  it("does not suggest until title and description are both set", () => {
    expect(readyForSuggest("Printer", "")).toBe(false);
    expect(readyForSuggest("", "jammed")).toBe(false);
    expect(readyForSuggest("Printer", "jammed")).toBe(true);
    expect(suggestDebounceMs).toBe(600);
  });

  it("clips ML description to 4000 chars and maps unknown categories to Other", () => {
    expect(clipForSuggest("x".repeat(suggestDescriptionMax + 10)).length).toBe(4000);
    expect(applyCategorySuggestion({ category: "Hardware", subcategory: "Printer" })).toEqual({
      category: "Hardware",
      subcategory: "Printer",
    });
    expect(applyCategorySuggestion({ category: "Nope" })).toEqual({
      category: "Other",
      subcategory: "",
    });
    expect(
      matchesSuggestion("Hardware", "Printer", { category: "Hardware", subcategory: "Printer" }),
    ).toBe(true);
  });
});
