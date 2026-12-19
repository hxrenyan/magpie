// Package budget keeps the price a request is held at (HoldPrice) for a
// provider's own spend cap. Gateway key limits are not enforced: a key
// that still has a limit written down is let through.
package budget

import (
	"encoding/json"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gwbudget"
	"github.com/yetone/magpie/internal/usage"
)

// Status is what a key has used of one limit. Nothing is counted now.
type Status struct {
	Period             string    `json:"period"`
	Days               int       `json:"days,omitempty"`
	Hours              int       `json:"hours,omitempty"`
	Start              time.Time `json:"start"`
	Reset              time.Time `json:"reset"`
	Calls              int       `json:"calls"`
	Tokens             int64     `json:"tokens"`
	Cost               float64   `json:"cost"`
	Unpriced           int       `json:"unpriced,omitempty"`
	InFlight           int       `json:"inFlight,omitempty"`
	Reserved           int64     `json:"reserved,omitempty"`
	ReservedCost       float64   `json:"reservedCost,omitempty"`
	TokenLimit         int64     `json:"tokenLimit,omitempty"`
	CostLimit          float64   `json:"costLimit,omitempty"`
	CacheReads         bool      `json:"cacheReads,omitempty"`
	Models             []string  `json:"models,omitempty"`
	TokensLeft         int64     `json:"tokensLeft"`
	CostLeft           float64   `json:"costLeft"`
	Spent              bool      `json:"spent"`
	Account            string    `json:"account,omitempty"`
	AccountWindow      string    `json:"accountWindow,omitempty"`
	ResetUnknown       bool      `json:"resetUnknown,omitempty"`
	UsedPct            int       `json:"usedPct,omitempty"`
	AccountUsed        float64   `json:"accountUsed,omitempty"`
	AccountUsedUnknown bool      `json:"accountUsedUnknown,omitempty"`
	Stopped            bool      `json:"stopped,omitempty"`
}

// Spend is calls, tokens and estimated cost over one window.
type Spend struct {
	Calls    int     `json:"calls"`
	Tokens   int64   `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced,omitempty"`
}

// Spending is what a key has used today, this month and in all.
type Spending struct {
	Today Spend `json:"today"`
	Month Spend `json:"month"`
	Total Spend `json:"total"`
}

// Refusal is why a key's request would have been turned away. Reserve
// never returns one.
type Refusal struct {
	Status
	Key string
}

func (r *Refusal) Error() string { return "gateway key limits are not enforced" }

func (r *Refusal) RetryAfter(time.Time) int { return 0 }

func (r *Refusal) ResetAt() time.Time { return time.Time{} }

// Limiter is the gateway budget point. It lets every request through.
type Limiter struct{}

func (Limiter) Reserve(access.Identity, int64, string, time.Time) (func(), gwbudget.Refusal) {
	return func() {}, nil
}

func (Limiter) Spent(access.Identity, time.Time) []access.SpentScope { return nil }

// Reserve lets the request through. release does nothing.
func Reserve(access.Identity, int64, string, time.Time) (func(), *Refusal) {
	return func() {}, nil
}

// Append writes the call to the usage ledger. It does not count the call
// against a gateway key's limit: a written limit is shown and not enforced.
func Append(r usage.Record) { usage.Append(r) }

// AppendWith is Append for a row that also has an Extra to tell.
func AppendWith(r usage.Record, x usage.Extra) { usage.AppendWith(r, x) }

// Forget drops nothing; there is no count to drop.
func Forget() {}

// described is a written limit with nothing used. The window is the one
// the limit would count in; Calls, Tokens and Cost stay zero, and Spent
// stays false, so a page can still show the cap without refusing anyone.
func described(l *access.Limit, now time.Time) Status {
	start, reset := l.Window(now)
	st := Status{
		Period: l.Period, Days: l.Days, Hours: l.Hours,
		Start: start, Reset: reset,
		TokenLimit: l.Tokens, CostLimit: l.Cost,
		TokensLeft: l.Tokens, CostLeft: l.Cost,
		CacheReads: l.CacheReads, Models: append([]string(nil), l.Models...),
		Account: l.Account, AccountWindow: l.AccountWindow, UsedPct: l.UsedPct,
	}
	if reset.IsZero() {
		st.ResetUnknown = true
	}
	return st
}

func written(k access.Key) []*access.Limit {
	if k.Limit == nil {
		return nil
	}
	out := []*access.Limit{k.Limit}
	for i := range k.More {
		out = append(out, &k.More[i])
	}
	return out
}

// Of is the key's first written limit, with nothing used. nil when the
// key has no limit.
func Of(k access.Key, now time.Time) *Status {
	ls := written(k)
	if len(ls) == 0 {
		return nil
	}
	st := described(ls[0], now)
	return &st
}

// All is every limit written on the key, each with nothing used. nil
// when the key has no limit.
func All(k access.Key, now time.Time) []Status {
	ls := written(k)
	if len(ls) == 0 {
		return nil
	}
	out := make([]Status, len(ls))
	for i, l := range ls {
		out[i] = described(l, now)
	}
	return out
}

// AllOf is All for each key.
func AllOf(keys []access.Key, now time.Time) [][]Status {
	out := make([][]Status, len(keys))
	for i, k := range keys {
		out[i] = All(k, now)
	}
	return out
}

// AllWithSpend is AllOf, and what each key has used today, this month and
// in all, read from the usage ledger. A written limit stays unspent.
func AllWithSpend(keys []access.Key, now time.Time) ([][]Status, []Spending) {
	spend := make([]Spending, len(keys))
	if len(keys) == 0 {
		return AllOf(keys, now), spend
	}
	day, _ := access.Window("day", now)
	month, _ := access.Window("month", now)
	at := map[string][]int{}
	for i, k := range keys {
		if k.ID == "" {
			continue
		}
		at[k.ID] = append(at[k.ID], i)
	}
	cost := usage.NewCoster()
	usage.Visit(time.Time{}, func(r usage.Record) {
		if r.IsRejected() || r.IsReported() || r.IsProbe() {
			return
		}
		noteSpend(spend, at[r.CallerKeyID], r, day, month, cost)
		if r.CallerIssuerID != "" && r.CallerIssuerID != r.CallerKeyID {
			noteSpend(spend, at[r.CallerIssuerID], r, day, month, cost)
		}
	})
	return AllOf(keys, now), spend
}

// noteSpend adds r to each listed key's today, month and total, when the
// call falls in that window. A try handed on is tokens only, not a call.
func noteSpend(spend []Spending, idx []int, r usage.Record, day, month time.Time, cost func(usage.Record) (float64, bool)) {
	if len(idx) == 0 {
		return
	}
	c, priced := cost(r)
	tokens := int64(r.Input + r.Output)
	unpriced := 0
	if !priced && tokens+int64(r.CacheRead+r.CacheWrite) > 0 {
		unpriced = 1
	}
	calls := 0
	if !r.HandedOn {
		calls = 1
	}
	for _, i := range idx {
		addSpend(&spend[i].Total, calls, tokens, c, unpriced)
		if !r.Time.Before(day) {
			addSpend(&spend[i].Today, calls, tokens, c, unpriced)
		}
		if !r.Time.Before(month) {
			addSpend(&spend[i].Month, calls, tokens, c, unpriced)
		}
	}
}

func addSpend(s *Spend, calls int, tokens int64, cost float64, unpriced int) {
	s.Calls += calls
	s.Tokens += tokens
	s.Cost += cost
	s.Unpriced += unpriced
}

// Binding is the key's first written limit. nil when there is none.
// Nothing is spent, so it does not pick a limit that would refuse.
func Binding(all []Status) *Status {
	if len(all) == 0 {
		return nil
	}
	st := all[0]
	return &st
}

// ModelOf is the model a request body names.
func ModelOf(body []byte) string {
	var v struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	return v.Model
}
