package itc

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"
)

// Columns maps each field to the headings that mean it. Headings are matched
// with case, spaces and punctuation removed.
var Columns = map[string][]string{
	"gstin":       {"supplier gstin", "gstin", "gstin of supplier", "gstin/uin"},
	"supplier":    {"supplier name", "supplier", "party", "party name", "trade name"},
	"number":      {"invoice no", "invoice number", "inv no", "bill no", "invoice"},
	"date":        {"invoice date", "inv date", "bill date", "date"},
	"value":       {"invoice value", "invoice total", "total", "gross amount"},
	"igst":        {"igst", "itc igst", "integrated tax"},
	"cgst":        {"cgst", "itc cgst", "central tax"},
	"sgst":        {"sgst", "itc sgst", "sgst/utgst", "utgst", "state tax", "state/ut tax"},
	"cess":        {"cess", "itc cess"},
	"creditTaken": {"credit taken on", "itc taken on", "itc date", "credit date"},
	"rcm":         {"reverse charge", "rcm"},
	"schedule1":   {"schedule i", "without consideration"},
	"deemed":      {"deemed paid", "s 15 2 b", "section 15 2 b"},
	"paid":        {"amount paid", "paid"},
	"paidOn":      {"payment date", "paid on", "date paid"},
}

// Template is the heading line of a blank register.
const Template = "Supplier GSTIN,Supplier name,Invoice no,Invoice date,Invoice value,IGST,CGST,SGST,Cess,Credit taken on,Reverse charge,Schedule I,Deemed paid,Amount paid,Payment date\n"

// ImportResult says what an import did, or why it did nothing.
type ImportResult struct {
	Added     int      `json:"added"`
	Unchanged int      `json:"unchanged"`
	Payments  int      `json:"payments"`
	Errors    []string `json:"errors"`
	Notes     []string `json:"notes"`
}

// Import reads a purchase register CSV into the register. It is all or
// nothing: if any row cannot be used, nothing is imported and every bad row is
// reported with its line number. A row that silently fell out would be an
// invoice whose reversal nobody sees.
//
// An invoice already in the register and identical is counted as unchanged.
// One already there with different figures is an error: correct it by
// removing it and importing again, so the change is deliberate.
func (r *Register) Import(src io.Reader, today Date, now time.Time) ImportResult {
	res := ImportResult{Errors: []string{}, Notes: []string{}}
	rd := csv.NewReader(src)
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	rows, err := rd.ReadAll()
	if err != nil {
		res.Errors = append(res.Errors, "the file is not readable CSV: "+err.Error())
		return res
	}
	if len(rows) < 2 {
		res.Errors = append(res.Errors, "the file has no invoice rows under a heading line")
		return res
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		ch := Canon(strings.TrimPrefix(h, "\ufeff"))
		for field, names := range Columns {
			for _, n := range names {
				if Canon(n) == ch {
					if _, dup := col[field]; dup {
						res.Errors = append(res.Errors, fmt.Sprintf("line 1: two columns mean %q (%q is the second)", field, h))
					}
					col[field] = i
				}
			}
		}
	}
	for _, need := range []string{"number", "date", "value"} {
		if _, ok := col[need]; !ok {
			res.Errors = append(res.Errors, fmt.Sprintf("line 1: no %q column (headings found: %s)", need, strings.Join(rows[0], ", ")))
		}
	}
	if _, ok := col["igst"]; !ok {
		if _, ok2 := col["cgst"]; !ok2 {
			res.Errors = append(res.Errors, "line 1: no credit columns (IGST, CGST, SGST, Cess): the reversal is a share of the credit taken")
		}
	}
	if len(res.Errors) > 0 {
		return res
	}

	type pending struct {
		inv  Invoice
		pay  *Payment
		line int
	}
	var batch []pending
	seen := map[string]pending{}
	existing := map[string]Invoice{}
	for _, inv := range r.Invoices {
		existing[inv.ID] = inv
	}
	for n, row := range rows[1:] {
		line := n + 2
		get := func(f string) string {
			if i, ok := col[f]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if strings.Join(row, "") == "" {
			continue
		}
		var errs []string
		money := func(f string) Paise {
			v, err := ParseRupees(get(f))
			if err != nil {
				errs = append(errs, f+": "+err.Error())
			}
			return v
		}
		date := func(f string) Date {
			v, err := ParseDate(get(f))
			if err != nil {
				errs = append(errs, f+": "+err.Error())
			}
			return v
		}
		yes := func(f string) bool {
			switch strings.ToLower(get(f)) {
			case "", "n", "no", "false", "0", "-":
				return false
			case "y", "yes", "true", "1":
				return true
			}
			errs = append(errs, fmt.Sprintf("%s: %q — write Y or N", f, get(f)))
			return false
		}
		inv := Invoice{
			GSTIN: strings.ToUpper(get("gstin")), Supplier: get("supplier"), Number: get("number"),
			Date: date("date"), Value: money("value"),
			ITC:         Heads{money("igst"), money("cgst"), money("sgst"), money("cess")},
			CreditTaken: date("creditTaken"), DeemedPaid: money("deemed"), AddedAt: now,
		}
		switch rcm, s1 := yes("rcm"), yes("schedule1"); {
		case rcm && s1:
			errs = append(errs, "marked both reverse charge and Schedule I")
		case rcm:
			inv.Exclusion = ReverseCharge
		case s1:
			inv.Exclusion = ScheduleI
		}
		if len(errs) == 0 {
			if err := inv.Check(); err != nil {
				errs = append(errs, err.Error())
			}
		}
		var pay *Payment
		paid, paidOn := money("paid"), date("paidOn")
		switch {
		case paid > 0 && paidOn.IsZero():
			errs = append(errs, "an amount paid with no payment date: the 180-day test turns on the date")
		case paid == 0 && !paidOn.IsZero():
			errs = append(errs, "a payment date with no amount")
		case paid > 0 && paidOn.After(today):
			errs = append(errs, "a payment dated after today")
		case paid > 0 && paid+inv.DeemedPaid > inv.Value:
			errs = append(errs, fmt.Sprintf("amount paid %s is more than the invoice value %s", paid, inv.Value))
		case paid > 0:
			pay = &Payment{PaidOn: paidOn, Amount: paid, Note: fmt.Sprintf("from import, line %d", line)}
		}
		if !inv.Date.IsZero() && inv.Date.After(today) {
			errs = append(errs, "the invoice date is after today")
		}
		if len(errs) > 0 {
			res.Errors = append(res.Errors, fmt.Sprintf("line %d: %s", line, strings.Join(errs, "; ")))
			continue
		}
		inv.ID = InvoiceKey(inv.GSTIN, inv.Supplier, inv.Number, inv.Date)
		if prev, dup := seen[inv.ID]; dup {
			res.Errors = append(res.Errors, fmt.Sprintf("line %d: invoice %q is the same invoice as line %d (%q) — numbers are compared without case, spaces or punctuation", line, inv.Number, prev.line, prev.inv.Number))
			continue
		}
		p := pending{inv, pay, line}
		seen[inv.ID] = p
		if old, ok := existing[inv.ID]; ok {
			if diff := sameInvoice(old, inv); diff != "" {
				res.Errors = append(res.Errors, fmt.Sprintf("line %d: invoice %q is already in the register with a different %s — remove it first if this one is the correction", line, inv.Number, diff))
				continue
			}
			res.Unchanged++
			if pay != nil {
				res.Notes = append(res.Notes, fmt.Sprintf("line %d: the payment columns were ignored because invoice %q is already in the register — record further payments in the Payments tab", line, inv.Number))
			}
			continue
		}
		batch = append(batch, p)
	}
	if len(res.Errors) > 0 {
		res.Added, res.Unchanged = 0, 0
		res.Notes = []string{}
		return res
	}
	for _, p := range batch {
		r.Invoices = append(r.Invoices, p.inv)
		res.Added++
	}
	for _, p := range batch {
		if p.pay != nil {
			p.pay.Invoice = p.inv.ID
			if _, err := r.RecordPayment(*p.pay, today, now); err != nil {
				res.Notes = append(res.Notes, fmt.Sprintf("line %d: payment not recorded: %v", p.line, err))
			} else {
				res.Payments++
			}
		}
	}
	return res
}

// sameInvoice names the first field that differs, or "".
func sameInvoice(a, b Invoice) string {
	switch {
	case !a.Date.Equal(b.Date):
		return "invoice date"
	case a.Value != b.Value:
		return "invoice value"
	case a.ITC != b.ITC:
		return "credit"
	case !a.CreditTaken.Equal(b.CreditTaken):
		return "credit-taken date"
	case a.Exclusion != b.Exclusion:
		return "reverse charge / Schedule I mark"
	case a.DeemedPaid != b.DeemedPaid:
		return "deemed-paid amount"
	}
	return ""
}
