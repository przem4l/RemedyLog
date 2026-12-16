import type { CategorySuggestion } from "../types/api";

export const ticketCatalog = {
  Hardware: ["Monitor", "PC", "Peripheral", "Printer"],
  Software: ["Active Directory", "Excel", "Outlook", "PowerPoint", "Teams", "Word"],
  Network: ["Router", "Server", "VPN", "Wifi"],
  Other: [],
} as const;

export type TicketCategory = keyof typeof ticketCatalog;

export const ticketCategoryNames = Object.keys(ticketCatalog) as TicketCategory[];

export const ticketPriorities = ["Low", "Medium", "High", "Critical"] as const;

export const ticketStatuses = ["Open", "Solved", "Client Approved", "Closed"] as const;

/** Statuses that no longer count as active work; mirrors isTerminalTicketStatus in the API. */
export const terminalTicketStatuses = ["Solved", "Client Approved", "Closed"] as const;

export function isTerminalStatus(status: string): boolean {
  return (terminalTicketStatuses as readonly string[]).includes(status);
}

export function subcategoriesFor(category: string): readonly string[] {
  if (category in ticketCatalog) {
    return ticketCatalog[category as TicketCategory];
  }
  return [];
}

export const suggestDebounceMs = 600;
export const suggestDescriptionMax = 4000;

export function readyForSuggest(title: string, description: string): boolean {
  return title.trim().length > 0 && description.trim().length > 0;
}

export function clipForSuggest(description: string): string {
  return description.trim().slice(0, suggestDescriptionMax);
}

export function applyCategorySuggestion(suggestion: {
  category: string;
  subcategory?: string | null;
}): { category: TicketCategory; subcategory: string } {
  const category = ticketCategoryNames.includes(suggestion.category as TicketCategory)
    ? (suggestion.category as TicketCategory)
    : "Other";
  const subs = subcategoriesFor(category);
  const wanted = suggestion.subcategory ?? "";
  const subcategory = subs.includes(wanted) ? wanted : (subs[0] ?? "");
  return { category, subcategory };
}

/** The ML suggestion fills the form only until the user picks a category themselves. */
export function categoryFromSuggestion(
  suggestion: { category: string; subcategory?: string | null },
  userPicked: boolean,
): { category: TicketCategory; subcategory: string } | null {
  return userPicked ? null : applyCategorySuggestion(suggestion);
}

/** ML is advisory: any failure resolves to no suggestion so it never blocks create. */
export async function loadCategorySuggestion(
  load: () => Promise<CategorySuggestion>,
): Promise<CategorySuggestion | null> {
  try {
    return await load();
  } catch {
    return null;
  }
}

/** Categories without subcategories (Other) send subcategory as null. */
export function subcategoryForCreate(category: string, subcategory: string): string | null {
  return subcategoriesFor(category).length > 0 ? subcategory : null;
}

export function matchesSuggestion(
  category: string,
  subcategory: string,
  suggestion: { category: string; subcategory?: string | null },
): boolean {
  const applied = applyCategorySuggestion(suggestion);
  return applied.category === category && applied.subcategory === subcategory;
}

export function suggestionConfidencePct(suggestion: CategorySuggestion): number | null {
  const n = suggestion.category_confidence;
  if (typeof n !== "number" || !Number.isFinite(n)) {
    return null;
  }
  return Math.round(Math.min(1, Math.max(0, n)) * 100);
}

export function suggestionIsWeak(suggestion: CategorySuggestion): boolean {
  return applyCategorySuggestion(suggestion).category === "Other";
}

export function formatSuggestionPath(suggestion: CategorySuggestion): string {
  const applied = applyCategorySuggestion(suggestion);
  if (applied.subcategory) {
    return `${applied.category} · ${applied.subcategory}`;
  }
  return applied.category;
}

export function suggestionHintText(suggestion: CategorySuggestion, matched: boolean): string {
  const pct = suggestionConfidencePct(suggestion);
  const confidence = pct === null ? "" : ` · ${pct}%`;
  if (suggestionIsWeak(suggestion)) {
    return `Suggested category: Other${confidence} (low confidence)`;
  }
  if (matched) {
    return `Suggested category${confidence}`;
  }
  return `Suggested category: ${formatSuggestionPath(suggestion)}${confidence}`;
}

/**
 * Text for the polite live region on the create form. Unlike the visible
 * hint, it names the category even when the selects already show it, so a
 * screen reader hears what the suggestion changed.
 */
export function suggestionStatusText(suggestion: CategorySuggestion, matched: boolean): string {
  const pct = suggestionConfidencePct(suggestion);
  const pctText = pct === null ? "" : `${pct}%`;
  const confidence = suggestionIsWeak(suggestion)
    ? ` (low confidence${pctText ? `, ${pctText}` : ""})`
    : pctText
      ? `, ${pctText} confidence`
      : "";
  const lead = matched ? "Suggested category applied" : "Suggested category";
  return `${lead}: ${formatSuggestionPath(suggestion)}${confidence}`;
}
