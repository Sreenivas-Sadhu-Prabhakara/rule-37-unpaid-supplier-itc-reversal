package itc

import (
	"fmt"
	"sort"
	"time"
)

// Status is where an invoice stands on the 180-day clock.
type Status string

const (
	StatusExcluded   Status = "excluded"     // reverse charge or Schedule I: no clock
	StatusNoCredit   Status = "no-credit"    // no credit taken: nothing to reverse
	StatusPaidInTime Status = "paid-in-time" // fully paid by day 180
	StatusCounting   Status = "counting"     // unpaid, day 180 not yet passed
	StatusReverse    Status = "reverse"      // day 180 passed with an unpaid part
	StatusReclaimed  Status = "reclaimed"    // reversed, then paid in full and re-claimed
)

// Reclaim is credit restored in one return period.
type Reclaim struct {
	Period   Period   `json:"period"`
	Amount   Heads    `json:"amount"`
	Payments []string `json:"payments"`
	// Deferred: the payment fell in a period before the reversal's own
	// return, so the re-claim is carried to that return — credit cannot be
	// re-claimed before it has been reversed.
	Deferred bool `json:"deferred"`
}

// Interest is the indicative section 50 interest on one reversal.
type Interest struct {
	Amount Heads `json:"amount"`
	// Start is the day before interest starts (so Days = End - Start).
	Start Date `json:"start"`
	End   Date `json:"end"`
	Days  int  `json:"days"`
	// EndBasis says what End is: "filed" (the date you filed), "due" (assumes
	// the return is filed on its due date) or "today" (overdue and growing).
	EndBasis string `json:"endBasis"`
	Basis    Basis  `json:"basis"`
	// Problem is set when interest cannot be worked out; Amount is then nil
	// and must not be read as "no interest".
	Problem string `json:"problem,omitempty"`
}

// InvoiceResult is the clock and the figures for one invoice.
type InvoiceResult struct {
	Invoice
	Status         Status    `json:"status"`
	Day180         Date      `json:"day180"`
	DaysLeft       int       `json:"daysLeft"`
	PaidTotal      Paise     `json:"paidTotal"`
	PaidBy180      Paise     `json:"paidBy180"`
	Unpaid         Paise     `json:"unpaid"`    // still owed today
	Unpaid180      Paise     `json:"unpaid180"` // owed at the end of day 180
	AtRisk         Heads     `json:"atRisk"`    // credit that reverses if nothing more is paid by day 180
	Reversal       Heads     `json:"reversal"`
	ReversalPeriod Period    `json:"reversalPeriod"`
	ReversalDue    Date      `json:"reversalDue"`
	Reclaims       []Reclaim `json:"reclaims"`
	Interest       *Interest `json:"interest,omitempty"`
}

// PeriodEntry is the rule 37 entry for one GSTR-3B: table 4(B)(2) reversals,
// table 4(A)(5) re-claims (also shown in 4(D)(1)), and indicative interest.
type PeriodEntry struct {
	Period    Period   `json:"period"`
	Key       string   `json:"key"`
	Label     string   `json:"label"`
	Due       Date     `json:"due"`
	Reversal  Heads    `json:"reversal"`
	Reclaim   Heads    `json:"reclaim"`
	Interest  Heads    `json:"interest"`
	Reversed  []string `json:"reversed"`  // invoice ids
	Reclaimed []string `json:"reclaimed"` // invoice ids
	// InterestProblems counts reversals whose interest could not be worked out.
	InterestProblems int `json:"interestProblems"`
	// InterestEstimated counts reversals whose interest runs to a date that is
	// not yet a filing date.
	InterestEstimated int     `json:"interestEstimated"`
	Filing            *Filing `json:"filing,omitempty"`
	// Changed is set when a filed period's figures no longer match what was
	// filed; Difference is now minus filed.
	Changed    bool      `json:"changed"`
	Difference *Snapshot `json:"difference,omitempty"`
	Overdue    bool      `json:"overdue"` // past due, not marked filed
	Open       bool      `json:"open"`    // the period has not ended yet
}

// Snapshot is the three figures a filing freezes.
type Snapshot struct {
	Reversal Heads `json:"reversal"`
	Reclaim  Heads `json:"reclaim"`
	Interest Heads `json:"interest"`
}

// Report is everything the interface shows.
type Report struct {
	Today       Date            `json:"today"`
	Draft       bool            `json:"draft"`
	Unconfirmed []string        `json:"unconfirmed"`
	Invoices    []InvoiceResult `json:"invoices"`
	Periods     []PeriodEntry   `json:"periods"`
	Counts      map[Status]int  `json:"counts"`
	Calendar    []Event         `json:"calendar"`
}

// Day180 is the last day the supplier can be paid in time.
func Day180(invoiceDate Date) Date { return invoiceDate.AddDays(PaymentWindowDays) }

// share is credit × amount / invoice value, head by head, rounded half away
// from zero to the paisa.
func share(itc Heads, amount, value Paise) Heads {
	return itc.Map(func(h Paise) Paise { return MulDiv(h, int64(amount), int64(value)) })
}

// Evaluate runs the clock over the whole register as of today.
func Evaluate(r *Register, today Date) Report {
	s := r.Settings
	rep := Report{Today: today, Unconfirmed: s.Unconfirmed(), Counts: map[Status]int{}}
	rep.Draft = len(rep.Unconfirmed) > 0

	byInvoice := map[string][]Payment{}
	for _, p := range r.EffectivePayments() {
		byInvoice[p.Invoice] = append(byInvoice[p.Invoice], p)
	}
	periods := map[string]*PeriodEntry{}
	entry := func(p Period) *PeriodEntry {
		k := p.Key()
		if periods[k] == nil {
			periods[k] = &PeriodEntry{Period: p, Key: k, Label: p.Label(), Due: p.Due(s.DueDay)}
		}
		return periods[k]
	}

	for _, inv := range r.Invoices {
		res := evaluateInvoice(r, inv, byInvoice[inv.ID], today)
		rep.Counts[res.Status]++
		if !res.Reversal.IsZero() {
			e := entry(res.ReversalPeriod)
			e.Reversal = e.Reversal.Add(res.Reversal)
			e.Reversed = append(e.Reversed, inv.ID)
			if res.Interest != nil {
				e.Interest = e.Interest.Add(res.Interest.Amount)
				if res.Interest.Problem != "" {
					e.InterestProblems++
				} else if res.Interest.EndBasis != "filed" {
					e.InterestEstimated++
				}
			}
		}
		for _, rc := range res.Reclaims {
			e := entry(rc.Period)
			e.Reclaim = e.Reclaim.Add(rc.Amount)
			e.Reclaimed = append(e.Reclaimed, inv.ID)
		}
		rep.Invoices = append(rep.Invoices, res)
	}

	// Filed periods with nothing in them now still appear: a filed figure that
	// has dropped to nil is a change the operator must see.
	for _, f := range r.Filings {
		if _, ok := r.CurrentFiling(f.Period); ok {
			if p, err := ParsePeriodKey(f.Period); err == nil {
				entry(p)
			}
		}
	}
	for _, e := range periods {
		e.Open = !e.Period.Last().Before(today)
		if f, ok := r.CurrentFiling(e.Key); ok {
			fc := f
			e.Filing = &fc
			diff := Snapshot{e.Reversal.Sub(f.Reversal), e.Reclaim.Sub(f.Reclaim), e.Interest.Sub(f.Interest)}
			if diff != (Snapshot{}) {
				e.Changed, e.Difference = true, &diff
			}
		} else {
			e.Overdue = today.After(e.Due)
		}
		rep.Periods = append(rep.Periods, *e)
	}
	sort.Slice(rep.Periods, func(i, j int) bool { return rep.Periods[i].Period.Before(rep.Periods[j].Period) })
	sort.SliceStable(rep.Invoices, func(i, j int) bool { return urgency(rep.Invoices[i]) < urgency(rep.Invoices[j]) })
	rep.Calendar = Calendar(r, rep, today)
	return rep
}

// urgency sorts reversals first, then the nearest deadlines.
func urgency(x InvoiceResult) int {
	switch x.Status {
	case StatusReverse:
		return -1000000 + x.DaysLeft
	case StatusCounting:
		return x.DaysLeft
	}
	return 1000000
}

func evaluateInvoice(r *Register, inv Invoice, pays []Payment, today Date) InvoiceResult {
	s := r.Settings
	res := InvoiceResult{Invoice: inv, Day180: Day180(inv.Date), Reclaims: []Reclaim{}}
	res.DaysLeft = res.Day180.Sub(today)
	for _, p := range pays {
		res.PaidTotal += p.Amount
		if !p.PaidOn.After(res.Day180) {
			res.PaidBy180 += p.Amount
		}
	}
	res.Unpaid = max(inv.Value-inv.DeemedPaid-res.PaidTotal, 0)
	res.Unpaid180 = max(inv.Value-inv.DeemedPaid-res.PaidBy180, 0)
	res.ReversalPeriod = PeriodOf(res.Day180, s.Frequency).Next()
	res.ReversalDue = res.ReversalPeriod.Due(s.DueDay)

	switch {
	case inv.Exclusion != NotExcluded:
		res.Status = StatusExcluded
		return res
	case inv.ITC.IsZero():
		res.Status = StatusNoCredit
		return res
	case !today.After(res.Day180):
		// Still inside the window: nothing reverses yet, but say what would.
		res.AtRisk = share(inv.ITC, res.Unpaid, inv.Value)
		if res.Unpaid == 0 {
			res.Status = StatusPaidInTime
		} else {
			res.Status = StatusCounting
		}
		return res
	case res.Unpaid180 == 0:
		res.Status = StatusPaidInTime
		return res
	}

	// Rule 37(1): reverse the credit proportionate to the amount not paid.
	res.Status = StatusReverse
	res.Reversal = share(inv.ITC, res.Unpaid180, inv.Value)

	// Rule 37(2): re-avail on payment, in the return for the period paid in.
	// Worked on the cumulative amount so part payments never drift by a paisa
	// and the re-claims add up to the reversal exactly once paid in full.
	var cum Paise
	var done Heads
	for _, p := range pays {
		if !p.PaidOn.After(res.Day180) || cum >= res.Unpaid180 {
			continue
		}
		cum = min(cum+p.Amount, res.Unpaid180)
		upto := share(inv.ITC, cum, inv.Value)
		amt := upto.Sub(done)
		done = upto
		per := PeriodOf(p.PaidOn, s.Frequency)
		deferred := per.Before(res.ReversalPeriod)
		if deferred {
			per = res.ReversalPeriod
		}
		if n := len(res.Reclaims); n > 0 && res.Reclaims[n-1].Period == per {
			res.Reclaims[n-1].Amount = res.Reclaims[n-1].Amount.Add(amt)
			res.Reclaims[n-1].Payments = append(res.Reclaims[n-1].Payments, p.ID)
			res.Reclaims[n-1].Deferred = res.Reclaims[n-1].Deferred || deferred
		} else {
			res.Reclaims = append(res.Reclaims, Reclaim{Period: per, Amount: amt, Payments: []string{p.ID}, Deferred: deferred})
		}
	}
	if cum >= res.Unpaid180 {
		res.Status = StatusReclaimed
	}
	res.Interest = interestOn(r, res, today)
	return res
}

// interestOn works out section 50 interest on one reversal, on the basis the
// operator chose. It runs to the date the reversal was filed; before that, to
// the due date (if still ahead) or to today (if overdue).
func interestOn(r *Register, res InvoiceResult, today Date) *Interest {
	s := r.Settings
	in := &Interest{Basis: s.Basis}
	if f, ok := r.CurrentFiling(res.ReversalPeriod.Key()); ok {
		in.End, in.EndBasis = f.FiledOn, "filed"
	} else if today.After(res.ReversalDue) {
		in.End, in.EndBasis = today, "today"
	} else {
		in.End, in.EndBasis = res.ReversalDue, "due"
	}
	switch s.Basis {
	case FromCreditTaken:
		if res.CreditTaken.IsZero() {
			in.Problem = "no date the credit was taken is recorded for this invoice, so interest on this basis cannot be worked out"
			return in
		}
		in.Start = res.CreditTaken
	case FromDay181:
		in.Start = res.Day180
	case OnlyIfLate:
		in.Start = res.ReversalDue
	default:
		in.Problem = fmt.Sprintf("unknown interest basis %q", s.Basis)
		return in
	}
	in.Days = max(in.End.Sub(in.Start), 0)
	in.Amount = res.Reversal.Map(func(h Paise) Paise { return MulDiv(h, s.RateBP*int64(in.Days), 10000*DaysInYear) })
	return in
}

// MarkFiled records that a period's rule 37 entries were reported in a
// GSTR-3B filed on filedOn. It is refused while any setting is unconfirmed,
// while interest is unknown for any reversal in it, for a period that has not
// ended, and for a period already marked filed.
func (r *Register) MarkFiled(key string, filedOn, today Date, now time.Time) (Filing, error) {
	p, err := ParsePeriodKey(key)
	if err != nil {
		return Filing{}, err
	}
	if want := PeriodOf(p.First(), r.Settings.Frequency); want != p {
		return Filing{}, fmt.Errorf("%s is not a %s return period", p.Label(), r.Settings.Frequency)
	}
	if u := r.Settings.Unconfirmed(); len(u) > 0 {
		return Filing{}, fmt.Errorf("confirm these settings against current rules first: %v — until then every figure is a draft", u)
	}
	if _, ok := r.CurrentFiling(key); ok {
		return Filing{}, fmt.Errorf("%s is already marked filed: a GSTR-3B cannot be revised, so any change goes in a later return", p.Label())
	}
	if filedOn.IsZero() || filedOn.After(today) {
		return Filing{}, fmt.Errorf("give the date the return was filed, not later than today")
	}
	if !p.Last().Before(filedOn) {
		return Filing{}, fmt.Errorf("the return for %s cannot be filed before the period ends on %s", p.Label(), p.Last().Display())
	}
	// Work out the figures as they will stand once this filing is recorded.
	trial := *r
	trial.Filings = append(append([]Filing{}, r.Filings...), Filing{Seq: len(r.Filings) + 1, Period: key, FiledOn: filedOn})
	rep := Evaluate(&trial, today)
	var e PeriodEntry
	for _, x := range rep.Periods {
		if x.Key == key {
			e = x
		}
	}
	if e.InterestProblems > 0 {
		return Filing{}, fmt.Errorf("interest could not be worked out for %d reversal(s) in %s: add the date credit was taken, or choose another interest basis", e.InterestProblems, p.Label())
	}
	f := Filing{Seq: len(r.Filings) + 1, Period: key, FiledOn: filedOn, Reversal: e.Reversal, Reclaim: e.Reclaim,
		Interest: e.Interest, Settings: r.Settings, RecordedAt: now}
	r.Filings = append(r.Filings, f)
	return f, nil
}

// WithdrawFiling records that a period was marked filed by mistake.
func (r *Register) WithdrawFiling(key, reason string, now time.Time) error {
	if _, ok := r.CurrentFiling(key); !ok {
		return fmt.Errorf("%s is not marked filed", key)
	}
	if reason == "" {
		return fmt.Errorf("say why the filing mark is being withdrawn")
	}
	r.Filings = append(r.Filings, Filing{Seq: len(r.Filings) + 1, Period: key, Withdrawn: true, Reason: reason, RecordedAt: now})
	return nil
}
