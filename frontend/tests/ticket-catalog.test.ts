import { describe, expect, it } from "vitest";

import {
  applyCategorySuggestion,
  categoryFromSuggestion,
  clipForSuggest,
  loadCategorySuggestion,
  formatSuggestionPath,
  matchesSuggestion,
  readyForSuggest,
  subcategoriesFor,
  subcategoryForCreate,
  suggestDescriptionMax,
  suggestionConfidencePct,
  suggestionHintText,
  suggestionIsWeak,
  suggestionStatusText,
  ticketCatalog,
  ticketCategoryNames,
  ticketPriorities,
  isTerminalStatus,
  terminalTicketStatuses,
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
  });

  it("fills the form from ML only until the user picks a category", () => {
    const suggestion = { category: "Network", subcategory: "VPN" };
    expect(categoryFromSuggestion(suggestion, false)).toEqual({
      category: "Network",
      subcategory: "VPN",
    });
    expect(categoryFromSuggestion(suggestion, true)).toBeNull();
  });

  it("swallows ML failures as no suggestion", async () => {
    await expect(
      loadCategorySuggestion(async () => {
        throw new Error("ml down");
      }),
    ).resolves.toBeNull();
    const suggestion = { category: "Hardware", subcategory: "Printer" };
    await expect(loadCategorySuggestion(async () => suggestion)).resolves.toBe(suggestion);
  });

  it("sends subcategory as null for Other", () => {
    expect(subcategoryForCreate("Other", "Printer")).toBeNull();
    expect(subcategoryForCreate("Hardware", "Printer")).toBe("Printer");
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

  it("formats suggestion confidence without NaN", () => {
    expect(
      suggestionConfidencePct({
        category: "Hardware",
        subcategory: "Printer",
        category_confidence: 0.81,
      }),
    ).toBe(81);
    expect(suggestionConfidencePct({ category: "Hardware" })).toBeNull();
    expect(suggestionConfidencePct({ category: "Hardware", category_confidence: Number.NaN })).toBe(
      null,
    );
    expect(suggestionIsWeak({ category: "Other", category_confidence: 0.22 })).toBe(true);
    expect(suggestionIsWeak({ category: "Hardware", subcategory: "Printer" })).toBe(false);
    expect(formatSuggestionPath({ category: "Hardware", subcategory: "Printer" })).toBe(
      "Hardware · Printer",
    );
    expect(
      suggestionHintText(
        {
          category: "Hardware",
          subcategory: "Printer",
          category_confidence: 0.81,
        },
        true,
      ),
    ).toBe("Suggested category · 81%");
    expect(suggestionHintText({ category: "Other", category_confidence: 0.22 }, true)).toBe(
      "Suggested category: Other · 22% (low confidence)",
    );
    expect(suggestionHintText({ category: "Hardware", subcategory: "Printer" }, true)).toBe(
      "Suggested category",
    );
    expect(
      suggestionHintText(
        { category: "Hardware", subcategory: "Printer", category_confidence: 0.81 },
        false,
      ),
    ).toBe("Suggested category: Hardware · Printer · 81%");
  });
});

describe("terminal ticket statuses", () => {
  it("are Solved, Client Approved and Closed, as in the API", () => {
    expect(terminalTicketStatuses).toEqual(["Solved", "Client Approved", "Closed"]);
    expect(ticketStatuses.filter((status) => !isTerminalStatus(status))).toEqual(["Open"]);
  });

  it("treats an unknown status as active", () => {
    expect(isTerminalStatus("Pending")).toBe(false);
  });
});

describe("suggestion status text", () => {
  it("names the suggested category in the status text even when applied", () => {
    expect(
      suggestionStatusText(
        { category: "Hardware", subcategory: "Printer", category_confidence: 0.81 },
        true,
      ),
    ).toBe("Suggested category applied: Hardware · Printer, 81% confidence");
    expect(suggestionStatusText({ category: "Network", subcategory: "Wifi" }, false)).toBe(
      "Suggested category: Network · Wifi",
    );
    expect(suggestionStatusText({ category: "Other", category_confidence: 0.22 }, true)).toBe(
      "Suggested category applied: Other (low confidence, 22%)",
    );
  });
});
