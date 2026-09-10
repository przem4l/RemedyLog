export const ticketCatalog = {
  Hardware: ["Monitor", "PC", "Peripheral", "Printer"],
  Software: ["Active Directory", "Excel", "Outlook", "PowerPoint", "Teams", "Word"],
  Network: ["Router", "Server", "VPN", "Wifi"],
  Other: [],
} as const;

export type TicketCategory = keyof typeof ticketCatalog;

export const ticketCategoryNames = Object.keys(ticketCatalog) as TicketCategory[];

export const ticketPriorities = ["Low", "Medium", "High", "Critical"] as const;

export function subcategoriesFor(category: string): readonly string[] {
  if (category in ticketCatalog) {
    return ticketCatalog[category as TicketCategory];
  }
  return [];
}
