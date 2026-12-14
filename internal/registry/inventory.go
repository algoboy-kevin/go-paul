package registry

import "sort"

// StoreCount is one store's verdict tally: how many of the data points that name
// it as a home were verified, how many nobody looked at, and how many an adapter
// looked for and did not find.
//
// It answers the question the inventory exists for — "which of my stores is
// unverified?" — instead of leaving a reader to assume all of them are watched
// (R9.3).
type StoreCount struct {
	Store    string `json:"store"`
	Verified int    `json:"verified"`
	Declared int    `json:"declared"`
	Missing  int    `json:"missing"`
}

// Total is the number of data points that name this store.
func (c StoreCount) Total() int { return c.Verified + c.Declared + c.Missing }

// Inventory counts one source per home, grouped by store, in store order. It is
// the model behind `inventory --by-store` and gen's per-store line; it reads the
// registry and decides nothing.
func Inventory(r Registry) []StoreCount {
	counts := map[string]*StoreCount{}
	for _, name := range r.Names() {
		for _, source := range r.Rows[name].Sources {
			if source.Store == "" {
				continue
			}
			count := counts[source.Store]
			if count == nil {
				count = &StoreCount{Store: source.Store}
				counts[source.Store] = count
			}
			switch source.Verdict {
			case VerdictVerified:
				count.Verified++
			case VerdictMissing:
				count.Missing++
			default:
				// declared, and anything paul cannot classify: the honest bucket
				// is "nobody proved it", which is what declared means.
				count.Declared++
			}
		}
	}
	out := make([]StoreCount, 0, len(counts))
	for _, count := range counts {
		out = append(out, *count)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Store < out[j].Store })
	return out
}
