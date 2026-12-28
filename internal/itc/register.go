package itc

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Exclusion takes an invoice off the 180-day clock, for a reason rule 37 gives.
type Exclusion string

const (
	NotExcluded Exclusion = ""
	// ReverseCharge: rule 37(1) applies "other than the supplies on which tax
	// is payable on reverse charge basis".
	ReverseCharge Exclusion = "reverse-charge"
	// ScheduleI: first proviso to rule 37(1) — supplies made without
	// consideration under Schedule I are deemed paid.
	ScheduleI Exclusion = "schedule-i"
)

// Invoice is one purchase invoice on which credit was taken. It is a working
// copy of the purchase register, not the statutory record.
type Invoice struct {
	ID       string `json:"id"` // see InvoiceKey
	GSTIN    string `json:"gstin"`
	Supplier string `json:"supplier"`
	Number   string `json:"number"`
	Date     Date   `json:"date"`
	// Value is the invoice value including tax — what is owed to the supplier.
	Value Paise `json:"value"`
	// ITC is the credit actually taken on the invoice, head by head.
	ITC Heads `json:"itc"`
	// CreditTaken is the date the credit was taken (or used). Needed only
	// for the "from the date credit was taken" interest basis.
	CreditTaken Date      `json:"creditTaken"`
	Exclusion   Exclusion `json:"exclusion"`
	// DeemedPaid: second proviso to rule 37(1) — any amount added to the
	// value under section 15(2)(b) is deemed paid.
	DeemedPaid Paise     `json:"deemedPaid"`
	AddedAt    time.Time `json:"addedAt"`
}

// Payment is one entry in the append-only payment log. PaidOn is the date the
// money reached the supplier, as the operator states it; RecordedAt is when it
// was typed in. A correction is a new entry naming the one it supersedes; an
// amount of nil in a correction voids the original.
type Payment struct {
	ID         string    `json:"id"`
	Invoice    string    `json:"invoice"`
	PaidOn     Date      `json:"paidOn"`
	Amount     Paise     `json:"amount"`
	Ref        string    `json:"ref"`
	Note       string    `json:"note"`
	Supersedes string    `json:"supersedes,omitempty"`
	RecordedAt time.Time `json:"recordedAt"`
}

// Filing records that the rule 37 entries for one return period were
// reported, in a GSTR-3B filed on FiledOn. It keeps a snapshot of the figures
// and of the settings they were worked with, so a later change — a payment
// recorded late, a corrected invoice, a different interest basis — shows up as
// a difference instead of quietly rewriting a return already filed. A
// withdrawal is a new entry with Withdrawn set.
type Filing struct {
	Seq        int       `json:"seq"`
	Period     string    `json:"period"`
	FiledOn    Date      `json:"filedOn"`
	Reversal   Heads     `json:"reversal"`
	Reclaim    Heads     `json:"reclaim"`
	Interest   Heads     `json:"interest"`
	Settings   Settings  `json:"settings"`
	Withdrawn  bool      `json:"withdrawn,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	RecordedAt time.Time `json:"recordedAt"`
}

// Register is everything the tool stores.
type Register struct {
	Settings Settings  `json:"settings"`
	Invoices []Invoice `json:"invoices"`
	Payments []Payment `json:"payments"`
	Filings  []Filing  `json:"filings"`
}

// New is an empty register with default, unconfirmed settings.
func New() *Register { return &Register{Settings: DefaultSettings()} }

// Normalise fills what an older or hand-edited file may leave out.
func (r *Register) Normalise() {
	if r.Settings.Confirmed == nil {
		r.Settings.Confirmed = map[string]bool{}
	}
	if r.Settings.Frequency == "" {
		r.Settings = DefaultSettings()
	}
}

var nonAlnum = regexp.MustCompile(`[^A-Z0-9]`)

// Canon strips case, spaces and punctuation, so "SM/001" and "sm-001" are
// the same invoice number and cannot become two invoices.
func Canon(s string) string { return nonAlnum.ReplaceAllString(strings.ToUpper(s), "") }

// InvoiceKey identifies an invoice: supplier (GSTIN, or name when there is
// none), invoice number and financial year — a supplier's numbering may
// restart each year.
func InvoiceKey(gstin, supplier, number string, date Date) string {
	who := Canon(gstin)
	if who == "" {
		who = "N" + Canon(supplier)
	}
	return fmt.Sprintf("%s|%s|%s", who, Canon(number), fyLabel(date.fy()))
}

var gstinShape = regexp.MustCompile(`^[0-9]{2}[A-Z0-9]{13}$`)

// Check refuses an invoice the engine cannot work with.
func (inv Invoice) Check() error {
	switch {
	case strings.TrimSpace(inv.Number) == "":
		return fmt.Errorf("no invoice number")
	case inv.Date.IsZero():
		return fmt.Errorf("no invoice date: the 180 days are counted from it")
	case Canon(inv.GSTIN) == "" && Canon(inv.Supplier) == "":
		return fmt.Errorf("no supplier GSTIN or name")
	case inv.GSTIN != "" && !gstinShape.MatchString(strings.ToUpper(strings.TrimSpace(inv.GSTIN))):
		return fmt.Errorf("supplier GSTIN %q is not 15 characters starting with a two-digit State code", inv.GSTIN)
	case inv.Value <= 0:
		return fmt.Errorf("no invoice value: the reversal is a share of it")
	case inv.ITC.IGST < 0 || inv.ITC.CGST < 0 || inv.ITC.SGST < 0 || inv.ITC.Cess < 0 || inv.DeemedPaid < 0:
		return fmt.Errorf("a negative credit or deemed-paid amount")
	case inv.ITC.Total() > inv.Value:
		return fmt.Errorf("credit of %s is more than the invoice value of %s", inv.ITC.Total(), inv.Value)
	case inv.DeemedPaid > inv.Value:
		return fmt.Errorf("deemed-paid amount is more than the invoice value")
	case inv.Exclusion != NotExcluded && inv.Exclusion != ReverseCharge && inv.Exclusion != ScheduleI:
		return fmt.Errorf("exclusion %q is not one this tool knows", inv.Exclusion)
	}
	return nil
}

// Invoice finds an invoice by key.
func (r *Register) Invoice(id string) (Invoice, bool) {
	for _, inv := range r.Invoices {
		if inv.ID == id {
			return inv, true
		}
	}
	return Invoice{}, false
}

// EffectivePayments are the payments that stand: every entry not superseded
// by a later one. The answer depends only on which entries exist, never on
// the order they were recorded in.
func (r *Register) EffectivePayments() []Payment {
	superseded := map[string]bool{}
	for _, p := range r.Payments {
		if p.Supersedes != "" {
			superseded[p.Supersedes] = true
		}
	}
	var out []Payment
	for _, p := range r.Payments {
		if !superseded[p.ID] && p.Amount > 0 {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].PaidOn.Before(out[j].PaidOn) })
	return out
}

// RecordPayment appends a payment, or a correction of one. Today is taken by
// the caller at the moment of entry: a payment cannot be dated in the future.
func (r *Register) RecordPayment(p Payment, today Date, now time.Time) (Payment, error) {
	if p.Supersedes != "" {
		var orig *Payment
		for i := range r.Payments {
			if r.Payments[i].ID == p.Supersedes {
				orig = &r.Payments[i]
			}
			if r.Payments[i].Supersedes == p.Supersedes {
				return Payment{}, fmt.Errorf("payment %s has already been corrected by %s: correct that entry instead", p.Supersedes, r.Payments[i].ID)
			}
		}
		if orig == nil {
			return Payment{}, fmt.Errorf("there is no payment %s to correct", p.Supersedes)
		}
		p.Invoice = orig.Invoice
		if strings.TrimSpace(p.Note) == "" {
			return Payment{}, fmt.Errorf("say why the payment is being corrected")
		}
	}
	inv, ok := r.Invoice(p.Invoice)
	if !ok {
		return Payment{}, fmt.Errorf("choose the invoice the payment is for")
	}
	if p.PaidOn.IsZero() {
		return Payment{}, fmt.Errorf("give the date the supplier was paid: the 180-day test turns on it")
	}
	if p.PaidOn.After(today) {
		return Payment{}, fmt.Errorf("the payment date %s is after today, %s: record a payment once it is made", p.PaidOn.Display(), today.Display())
	}
	if p.Amount < 0 || (p.Amount == 0 && p.Supersedes == "") {
		return Payment{}, fmt.Errorf("give the amount paid, more than nil")
	}
	paid := Paise(0)
	for _, e := range r.EffectivePayments() {
		if e.Invoice == inv.ID && e.ID != p.Supersedes {
			paid += e.Amount
		}
	}
	if paid+p.Amount+inv.DeemedPaid > inv.Value {
		return Payment{}, fmt.Errorf("this would make the payments %s, more than the invoice value of %s: check the amount, or correct an earlier payment", (paid + p.Amount + inv.DeemedPaid), inv.Value)
	}
	p.ID = fmt.Sprintf("P%d", len(r.Payments)+1)
	p.RecordedAt = now
	r.Payments = append(r.Payments, p)
	return p, nil
}

// RemoveInvoice takes an invoice out of the working register — for an import
// mistake. An invoice with payments standing against it cannot be removed:
// void the payments first, so the log keeps its own trail.
func (r *Register) RemoveInvoice(id string) error {
	for _, p := range r.EffectivePayments() {
		if p.Invoice == id {
			return fmt.Errorf("payment %s stands against this invoice: void it with a correction first", p.ID)
		}
	}
	for i, inv := range r.Invoices {
		if inv.ID == id {
			r.Invoices = append(r.Invoices[:i], r.Invoices[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no invoice %s", id)
}

// CurrentFiling is the standing filing record for a period, if any.
func (r *Register) CurrentFiling(period string) (Filing, bool) {
	var cur Filing
	found := false
	for _, f := range r.Filings {
		if f.Period == period && (!found || f.Seq > cur.Seq) {
			cur, found = f, true
		}
	}
	if !found || cur.Withdrawn {
		return Filing{}, false
	}
	return cur, true
}
