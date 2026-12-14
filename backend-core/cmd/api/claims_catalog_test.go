package main

import (
	"encoding/csv"
	"os"
	"regexp"
	"slices"
	"testing"
)

// TestClaimsCatalogMatchesMLAndSPA pins the claim that ticket create, the
// SPA create form, and the ML labels use the same category tree
// (docs/architecture.md §9): ticketCatalog must equal the category and
// subcategory pairs in service-ml/app/data/data.csv plus "Other", and the
// ticketCatalog literal in frontend/src/tickets/catalog.ts.
func TestClaimsCatalogMatchesMLAndSPA(t *testing.T) {
	norm := func(m map[string][]string) map[string][]string {
		out := map[string][]string{}
		for k, v := range m {
			s := slices.Clone(v)
			slices.Sort(s)
			out[k] = slices.Compact(s)
		}
		return out
	}
	equal := func(a, b map[string][]string) bool {
		if len(a) != len(b) {
			return false
		}
		for k, v := range a {
			if w, ok := b[k]; !ok || !slices.Equal(v, w) {
				return false
			}
		}
		return true
	}
	goCatalog := norm(ticketCatalog)

	f, err := os.Open("../../../service-ml/app/data/data.csv")
	if err != nil {
		t.Fatalf("open ML dataset: %v", err)
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("read ML dataset: %v", err)
	}
	ml := map[string][]string{"Other": {}}
	for _, rec := range records[1:] {
		ml[rec[1]] = append(ml[rec[1]], rec[2])
	}
	if ml = norm(ml); !equal(goCatalog, ml) {
		t.Errorf("ticketCatalog = %v\nML labels + Other = %v", goCatalog, ml)
	}

	src, err := os.ReadFile("../../../frontend/src/tickets/catalog.ts")
	if err != nil {
		t.Fatalf("read SPA catalog: %v", err)
	}
	block := regexp.MustCompile(`(?s)export const ticketCatalog = \{(.*?)\} as const;`).FindSubmatch(src)
	if block == nil {
		t.Fatal("ticketCatalog literal not found in frontend/src/tickets/catalog.ts")
	}
	spa := map[string][]string{}
	entry := regexp.MustCompile(`(\w+): \[([^\]]*)\]`)
	quoted := regexp.MustCompile(`"([^"]+)"`)
	for _, m := range entry.FindAllSubmatch(block[1], -1) {
		subs := []string{}
		for _, q := range quoted.FindAllSubmatch(m[2], -1) {
			subs = append(subs, string(q[1]))
		}
		spa[string(m[1])] = subs
	}
	if spa = norm(spa); !equal(goCatalog, spa) {
		t.Errorf("ticketCatalog = %v\nSPA ticketCatalog = %v", goCatalog, spa)
	}
}
