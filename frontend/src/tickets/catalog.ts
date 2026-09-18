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

export function matchesSuggestion(
  category: string,
  subcategory: string,
  suggestion: { category: string; subcategory?: string | null },
): boolean {
  const applied = applyCategorySuggestion(suggestion);
  return applied.category === category && applied.subcategory === subcategory;
}
