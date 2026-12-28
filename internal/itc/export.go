package itc

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// ExportGSTR3B writes the rule 37 entry for every return period: exact
// paise, and each head rounded to the rupee as section 170 does. It is this
// tool's own working layout, not a portal upload format.
func ExportGSTR3B(w io.Writer, rep Report) error {
	cw := csv.NewWriter(w)
	head := []string{"Status", "Return period", "Due date", "Filed on", "Line", "IGST", "CGST", "SGST/UTGST", "Cess", "Total", "Note"}
	if err := cw.Write(head); err != nil {
		return err
	}
	stamp := "settings confirmed"
	if rep.Draft {
		stamp = "DRAFT - settings not confirmed"
	}
	for _, p := range rep.Periods {
		filed := ""
		if p.Filing != nil {
			filed = p.Filing.FiledOn.ISO()
		}
		note := ""
		switch {
		case p.Changed:
			note = "CHANGED since filed - see the tool"
		case p.InterestProblems > 0:
			note = fmt.Sprintf("interest unknown for %d reversal(s)", p.InterestProblems)
		case p.InterestEstimated > 0:
			note = "interest indicative, to a date not yet filed"
		}
		lines := []struct {
			name string
			h    Heads
		}{
			{"Table 4(B)(2) ITC reversed (rule 37)", p.Reversal},
			{"Table 4(B)(2) rounded to rupee (s.170)", p.Reversal.Map(Paise.Rupees)},
			{"Table 4(A)(5) ITC re-claimed (also in 4(D)(1))", p.Reclaim},
			{"Table 4(A)(5) rounded to rupee (s.170)", p.Reclaim.Map(Paise.Rupees)},
			{"Interest u/s 50, indicative", p.Interest},
		}
		for _, l := range lines {
			rec := []string{stamp, p.Label, p.Due.ISO(), filed, l.name,
				rupees(l.h.IGST), rupees(l.h.CGST), rupees(l.h.SGST), rupees(l.h.Cess), rupees(l.h.Total()), note}
			if err := cw.Write(rec); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

// ExportInvoices writes the clock for every invoice.
func ExportInvoices(w io.Writer, rep Report) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"Supplier GSTIN", "Supplier", "Invoice no", "Invoice date", "Invoice value", "Credit taken",
		"Status", "Day 180", "Days left", "Paid by day 180", "Unpaid at day 180", "Unpaid today", "Reversal", "Reversal return",
		"Re-claimed", "Interest", "Interest from (exclusive)", "Interest to", "Interest note"}); err != nil {
		return err
	}
	for _, x := range rep.Invoices {
		var rc Heads
		for _, c := range x.Reclaims {
			rc = rc.Add(c.Amount)
		}
		rp, intr, from, to, note := "", "", "", "", ""
		if !x.Reversal.IsZero() {
			rp = x.ReversalPeriod.Label()
		}
		if x.Interest != nil {
			intr, note = rupees(x.Interest.Amount.Total()), "to "+x.Interest.EndBasis+" date"
			from, to = x.Interest.Start.ISO(), x.Interest.End.ISO()
			if x.Interest.Problem != "" {
				intr, from, note = "UNKNOWN", "", x.Interest.Problem
			}
		}
		rec := []string{x.GSTIN, x.Supplier, x.Number, x.Date.ISO(), rupees(x.Value), rupees(x.ITC.Total()),
			string(x.Status), x.Day180.ISO(), strconv.Itoa(x.DaysLeft), rupees(x.PaidBy180), rupees(x.Unpaid180), rupees(x.Unpaid),
			rupees(x.Reversal.Total()), rp, rupees(rc.Total()), intr, from, to, note}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// rupees writes paise as a plain decimal a spreadsheet reads as a number.
func rupees(p Paise) string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}
