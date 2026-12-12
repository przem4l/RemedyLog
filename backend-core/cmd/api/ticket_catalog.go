package main

// ticketCatalog is the canonical category -> subcategories list accepted on
// ticket create. It mirrors frontend/src/tickets/catalog.ts (what the create
// form offers) and the labels the ML service is trained on
// (service-ml/app/data/data.csv); "Other" is the ML fallback and has no
// subcategories. Keep the three in sync.
var ticketCatalog = map[string][]string{
	"Hardware": {"Monitor", "PC", "Peripheral", "Printer"},
	"Software": {"Active Directory", "Excel", "Outlook", "PowerPoint", "Teams", "Word"},
	"Network":  {"Router", "Server", "VPN", "Wifi"},
	"Other":    {},
}

// validTicketCategory reports whether category is in the catalog and
// subcategory, when set, belongs to it.
func validTicketCategory(category string, subcategory string, hasSubcategory bool) bool {
	subs, ok := ticketCatalog[category]
	if !ok {
		return false
	}
	if !hasSubcategory {
		return true
	}
	for _, s := range subs {
		if s == subcategory {
			return true
		}
	}
	return false
}

// ML request limits; they match TicketRequest in service-ml/app/main.py
// (pydantic max_length counts characters, so truncate by runes).
const (
	mlTitleMaxRunes       = 255
	mlDescriptionMaxRunes = 4000
)

func truncateRunes(s string, max int) string {
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}
