package itc

import (
	"fmt"
	"sort"
	"time"
)

// Event is one dated line in the calendar.
type Event struct {
	Date   Date   `json:"date"`
	Kind   string `json:"kind"` // day180 | return | rule37a | sec16-4
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Amount Paise  `json:"amount"`
	Past   bool   `json:"past"`
}

// Calendar lists, from the register: each unpaid invoice's day 180 within
// WarnDays or already past and not yet reversed in a filed return; each
// return period with a rule 37 entry and its due date; and, for every
// financial year the register has invoices in, the two yearly dates the law
// check of 22 December 2026 names. Rule 37A reversals (supplier has not filed
// GSTR-3B) are released by a different event and are NOT tracked by this tool:
// the dates are here so they are not forgotten.
func Calendar(r *Register, rep Report, today Date) []Event {
	var out []Event
	for _, x := range rep.Invoices {
		if x.Status == StatusCounting && x.DaysLeft <= WarnDays {
			out = append(out, Event{Date: x.Day180, Kind: "day180",
				Title:  fmt.Sprintf("Day 180: %s, invoice %s", x.Supplier, x.Number),
				Detail: fmt.Sprintf("Pay %s by this day or %s of credit reverses in the GSTR-3B for %s.", x.Unpaid, x.AtRisk.Total(), x.ReversalPeriod.Label()),
				Amount: x.AtRisk.Total()})
		}
	}
	for _, p := range rep.Periods {
		if p.Reversal.IsZero() && p.Reclaim.IsZero() {
			continue
		}
		status := "not marked filed"
		if p.Filing != nil {
			status = "marked filed on " + p.Filing.FiledOn.Display()
		}
		out = append(out, Event{Date: p.Due, Kind: "return", Past: p.Due.Before(today),
			Title:  fmt.Sprintf("GSTR-3B for %s due", p.Label),
			Detail: fmt.Sprintf("Table 4(B)(2) reversal %s; table 4(A)(5) re-claim %s; %s.", p.Reversal.Total(), p.Reclaim.Total(), status),
			Amount: p.Reversal.Total()})
	}
	years := map[int]bool{}
	for _, inv := range r.Invoices {
		years[inv.Date.fy()] = true
	}
	for fy := range years {
		label := fyLabel(fy)
		sep30, nov30 := D(fy+1, time.September, 30), D(fy+1, time.November, 30)
		out = append(out,
			Event{Date: sep30, Kind: "rule37a", Past: sep30.Before(today),
				Title:  fmt.Sprintf("Rule 37A check for %s purchases", label),
				Detail: "Has every supplier filed GSTR-3B for the periods you took credit in? Credit on invoices from suppliers who have not must be reversed under rule 37A. Not tracked by this tool."},
			Event{Date: nov30, Kind: "sec16-4", Past: nov30.Before(today),
				Title:  fmt.Sprintf("Last day for %s credit, and for rule 37A reversals without interest", label),
				Detail: "Section 16(4): credit on " + label + " invoices not taken by 30 November (or the date you file GSTR-9, if earlier) is lost. Rule 37A reversals made by this date carry no interest. Re-claims under rule 37 are not subject to this limit (rule 37(4))."})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out
}
