package itc

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2027, 6, 1, 10, 0, 0, 0, time.UTC)

// confirmed is a register with every setting checked, so filings are allowed.
func confirmed(freq Frequency, due int, basis Basis) *Register {
	r := New()
	r.Settings.Frequency, r.Settings.DueDay, r.Settings.Basis = freq, due, basis
	for _, k := range SettingKeys {
		r.Settings.Confirmed[k] = true
	}
	return r
}

// The worked example: ₹1,18,000 invoice of 15 July 2026 with ₹18,000 IGST credit.
func example(r *Register) Invoice {
	inv := Invoice{GSTIN: "27AAPFU0939F1ZV", Supplier: "Sundar Metals", Number: "SM/001", Date: D(2026, 7, 15),
		Value: 11800000, ITC: Heads{IGST: 1800000}, CreditTaken: D(2026, 8, 20)}
	inv.ID = InvoiceKey(inv.GSTIN, inv.Supplier, inv.Number, inv.Date)
	r.Invoices = append(r.Invoices, inv)
	return inv
}

func pay(t *testing.T, r *Register, inv string, on Date, amt Paise, today Date) Payment {
	t.Helper()
	p, err := r.RecordPayment(Payment{Invoice: inv, PaidOn: on, Amount: amt}, today, now)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func result(rep Report, id string) InvoiceResult {
	for _, x := range rep.Invoices {
		if x.ID == id {
			return x
		}
	}
	return InvoiceResult{}
}

func period(rep Report, key string) PeriodEntry {
	for _, p := range rep.Periods {
		if p.Key == key {
			return p
		}
	}
	return PeriodEntry{}
}

// Risk 1: the reversal lands in the wrong return. Day 180 is the invoice date
// plus 180 days, paid on day 180 is in time, and the reversal goes in the
// return for the period after the one day 180 falls in.
func TestDay180AndReversalPeriod(t *testing.T) {
	if Day180(D(2026, 7, 15)) != D(2027, 1, 11) {
		t.Fatalf("day 180 of 15 Jul 2026 = %v, want 11 Jan 2027", Day180(D(2026, 7, 15)))
	}
	cases := []struct {
		inv       Date
		freq      Frequency
		due       int
		wantKey   string
		wantDue   Date
		situation string
	}{
		{D(2026, 7, 15), Monthly, 20, "2027-02", D(2027, 3, 20), "day 180 = 11 Jan → February return"},
		{D(2026, 8, 4), Monthly, 20, "2027-02", D(2027, 3, 20), "day 180 = 31 Jan, last day of the month → still February"},
		{D(2026, 8, 5), Monthly, 20, "2027-03", D(2027, 4, 20), "day 180 = 1 Feb → March: one day of invoice date moves a whole return"},
		{D(2026, 7, 15), Quarterly, 22, "2027-04Q", D(2027, 7, 22), "quarterly: day 180 in Jan–Mar → Apr–Jun return"},
		{D(2026, 2, 28), Monthly, 20, "2026-09", D(2026, 10, 20), "28 Feb 2026 + 180 = 27 Aug 2026"},
	}
	for _, c := range cases {
		r := confirmed(c.freq, c.due, FromDay181)
		inv := Invoice{Supplier: "X", Number: "1", Date: c.inv, Value: 11800, ITC: Heads{IGST: 1800}}
		inv.ID = "x"
		r.Invoices = []Invoice{inv}
		x := Evaluate(r, D(2027, 12, 1)).Invoices[0]
		if x.ReversalPeriod.Key() != c.wantKey || x.ReversalDue != c.wantDue {
			t.Errorf("%s: got %s due %v", c.situation, x.ReversalPeriod.Key(), x.ReversalDue)
		}
	}
}

func TestPaidOnDay180IsInTimeAndDay181IsNot(t *testing.T) {
	for _, c := range []struct {
		on     Date
		status Status
	}{{D(2027, 1, 11), StatusPaidInTime}, {D(2027, 1, 12), StatusReclaimed}} {
		r := confirmed(Monthly, 20, FromDay181)
		inv := example(r)
		pay(t, r, inv.ID, c.on, inv.Value, D(2027, 2, 1))
		x := Evaluate(r, D(2027, 2, 1)).Invoices[0]
		if x.Status != c.status {
			t.Errorf("paid in full on %v: status %s, want %s", c.on, x.Status, c.status)
		}
	}
}

// Risk 1 again: a part payment reverses only the unpaid share.
func TestPartPaymentReversesProportionally(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	pay(t, r, inv.ID, D(2026, 9, 1), 5000000, D(2027, 2, 1))
	rep := Evaluate(r, D(2027, 2, 1))
	x := rep.Invoices[0]
	if x.Status != StatusReverse || x.Unpaid180 != 6800000 || x.Reversal.IGST != 1037288 {
		t.Fatalf("got status %s unpaid %d reversal %d; want reverse, 68,000.00, 10,372.88", x.Status, x.Unpaid180, x.Reversal.IGST)
	}
	if p := period(rep, "2027-02"); p.Reversal.IGST != 1037288 || p.Reversal.Map(Paise.Rupees).IGST != 1037300 {
		t.Fatalf("February entry %+v", p.Reversal)
	}
}

func TestExclusionsAndNoCreditNeverReverse(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	for i, ex := range []Exclusion{ReverseCharge, ScheduleI} {
		r.Invoices = append(r.Invoices, Invoice{ID: string(rune('a' + i)), Supplier: "X", Number: "1", Date: D(2026, 1, 1), Value: 100000, ITC: Heads{IGST: 18000}, Exclusion: ex})
	}
	r.Invoices = append(r.Invoices, Invoice{ID: "c", Supplier: "Y", Number: "2", Date: D(2026, 1, 1), Value: 100000})
	rep := Evaluate(r, D(2027, 1, 1))
	if len(rep.Periods) != 0 || rep.Counts[StatusExcluded] != 2 || rep.Counts[StatusNoCredit] != 1 {
		t.Fatalf("periods %v counts %v", rep.Periods, rep.Counts)
	}
}

func TestDeemedPaidReducesTheUnpaidAmount(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	r.Invoices[0].DeemedPaid = 1800000 // s.15(2)(b) amount
	x := result(Evaluate(r, D(2027, 2, 1)), inv.ID)
	if x.Unpaid180 != 10000000 || x.Reversal.IGST != MulDiv(1800000, 10000000, 11800000) {
		t.Fatalf("unpaid %d reversal %d", x.Unpaid180, x.Reversal.IGST)
	}
}

// Risk 4: the re-claim lands in the period of payment, never before its own
// reversal, and the re-claims add up to the reversal exactly.
func TestReclaimFollowsPaymentAndNeverPrecedesReversal(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	pay(t, r, inv.ID, D(2027, 1, 25), 5900000, D(2027, 5, 1)) // January: before the February reversal
	pay(t, r, inv.ID, D(2027, 4, 3), 5900000, D(2027, 5, 1))  // April
	rep := Evaluate(r, D(2027, 5, 1))
	x := rep.Invoices[0]
	if x.Status != StatusReclaimed || len(x.Reclaims) != 2 {
		t.Fatalf("status %s reclaims %+v", x.Status, x.Reclaims)
	}
	if x.Reclaims[0].Period.Key() != "2027-02" || !x.Reclaims[0].Deferred || x.Reclaims[0].Amount.IGST != 900000 {
		t.Errorf("first re-claim %+v: want February, deferred, 9,000.00", x.Reclaims[0])
	}
	if x.Reclaims[1].Period.Key() != "2027-04" || x.Reclaims[1].Deferred || x.Reclaims[1].Amount.IGST != 900000 {
		t.Errorf("second re-claim %+v: want April 9,000.00", x.Reclaims[1])
	}
	if feb := period(rep, "2027-02"); feb.Reversal.IGST != 1800000 || feb.Reclaim.IGST != 900000 {
		t.Errorf("February: reversal %d re-claim %d", feb.Reversal.IGST, feb.Reclaim.IGST)
	}
}

func TestReclaimsNeverDriftFromTheReversal(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	r.Invoices = []Invoice{{ID: "a", Supplier: "X", Number: "1", Date: D(2026, 1, 1), Value: 30000, ITC: Heads{IGST: 10000, CGST: 1, Cess: 7}}}
	today := D(2027, 1, 1)
	for _, d := range []Date{D(2026, 8, 1), D(2026, 9, 1), D(2026, 10, 1)} {
		pay(t, r, "a", d, 10000, today)
	}
	x := Evaluate(r, today).Invoices[0]
	var sum Heads
	for _, c := range x.Reclaims {
		sum = sum.Add(c.Amount)
	}
	if sum != x.Reversal || x.Reclaims[0].Amount.IGST+x.Reclaims[1].Amount.IGST+x.Reclaims[2].Amount.IGST != 10000 {
		t.Fatalf("re-claims %+v sum %+v, reversal %+v", x.Reclaims, sum, x.Reversal)
	}
}

// Risk 3: interest on each basis, against the hand calculation; and an
// unknown start date is reported, never shown as nil interest.
func TestInterestOnEachBasis(t *testing.T) {
	cases := []struct {
		basis Basis
		days  int
		want  Paise
	}{
		// 10,372.88 x 18% x 68/365 = 347.846 → 347.85 (11 Jan → 20 Mar 2027)
		{FromDay181, 68, 34785},
		// 10,372.88 x 18% x 212/365 = 1,084.46 (20 Aug 2026 → 20 Mar 2027)
		{FromCreditTaken, 212, 108446},
		// filed on the due date: nothing on this basis
		{OnlyIfLate, 0, 0},
	}
	for _, c := range cases {
		r := confirmed(Monthly, 20, c.basis)
		inv := example(r)
		pay(t, r, inv.ID, D(2026, 9, 1), 5000000, D(2027, 2, 1))
		if _, err := r.MarkFiled("2027-02", D(2027, 3, 20), D(2027, 3, 25), now); err != nil {
			t.Fatal(err)
		}
		x := Evaluate(r, D(2027, 3, 25)).Invoices[0]
		if x.Interest.Problem != "" || x.Interest.Days != c.days || x.Interest.Amount.IGST != c.want || x.Interest.EndBasis != "filed" {
			t.Errorf("%s: %+v, want %d days %d paise", c.basis, x.Interest, c.days, c.want)
		}
	}
}

func TestLateReversalChargesInterestOnEveryBasis(t *testing.T) {
	r := confirmed(Monthly, 20, OnlyIfLate)
	inv := example(r)
	// Not filed, and today is 30 days past the 20 March due date.
	x := result(Evaluate(r, D(2027, 4, 19)), inv.ID)
	if x.Interest.EndBasis != "today" || x.Interest.Days != 30 || x.Interest.Amount.IGST != MulDiv(1800000, 1800*30, 3650000) {
		t.Fatalf("%+v", x.Interest)
	}
	if !period(Evaluate(r, D(2027, 4, 19)), "2027-02").Overdue {
		t.Fatal("an unfiled period past its due date must be overdue")
	}
}

func TestMissingCreditDateIsAProblemNotNil(t *testing.T) {
	r := confirmed(Monthly, 20, FromCreditTaken)
	inv := example(r)
	r.Invoices[0].CreditTaken = Date{}
	rep := Evaluate(r, D(2027, 3, 25))
	x := result(rep, inv.ID)
	if x.Interest == nil || x.Interest.Problem == "" {
		t.Fatalf("interest %+v: want a problem", x.Interest)
	}
	if p := period(rep, "2027-02"); p.InterestProblems != 1 {
		t.Fatalf("period problems %d", p.InterestProblems)
	}
	if _, err := r.MarkFiled("2027-02", D(2027, 3, 20), D(2027, 3, 25), now); err == nil || !strings.Contains(err.Error(), "interest") {
		t.Fatalf("filing with unknown interest must be refused, got %v", err)
	}
}

// Risk 3, structurally: unconfirmed settings make everything a draft and block filing;
// changing a figure un-confirms it.
func TestDraftUntilEverySettingIsConfirmed(t *testing.T) {
	r := New()
	example(r)
	if rep := Evaluate(r, D(2027, 3, 25)); !rep.Draft || len(rep.Unconfirmed) != 4 {
		t.Fatalf("draft %v unconfirmed %v", rep.Draft, rep.Unconfirmed)
	}
	if _, err := r.MarkFiled("2027-02", D(2027, 3, 20), D(2027, 3, 25), now); err == nil {
		t.Fatal("filing must be refused while settings are unconfirmed")
	}
	all := r.Settings
	all.Confirmed = map[string]bool{"frequency": true, "dueDay": true, "rate": true, "basis": true}
	r.Settings = r.Settings.Apply(all)
	if len(r.Settings.Unconfirmed()) != 0 {
		t.Fatalf("fresh ticks must confirm: %v", r.Settings.Unconfirmed())
	}
	// Change the rate but send the old (stale) tick along with it.
	next := r.Settings
	next.RateBP = 2400
	next.Confirmed = map[string]bool{"frequency": true, "dueDay": true, "rate": true, "basis": true}
	r.Settings = r.Settings.Apply(next)
	if u := r.Settings.Unconfirmed(); len(u) != 1 || u[0] != "rate" {
		t.Fatalf("a changed rate must be unconfirmed, got %v", u)
	}
}

func TestSettingsValidation(t *testing.T) {
	s := DefaultSettings()
	s.Frequency = Quarterly
	s.DueDay = 20
	if s.Validate() == nil {
		t.Fatal("a quarterly due day of 20 must be refused: it is the 22nd or the 24th by State")
	}
	s.DueDay = 24
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.RateBP = 2500
	if s.Validate() == nil {
		t.Fatal("rate over 24% must be refused")
	}
}

// Risk 2: a payment recorded late, back-dated into the window, must not
// silently rewrite a return already filed.
func TestFiledPeriodShowsChangeWhenAPaymentIsBackDated(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	if _, err := r.MarkFiled("2027-02", D(2027, 3, 18), D(2027, 3, 25), now); err != nil {
		t.Fatal(err)
	}
	if p := period(Evaluate(r, D(2027, 3, 25)), "2027-02"); p.Changed || p.Filing.Reversal.IGST != 1800000 {
		t.Fatalf("freshly filed: %+v", p)
	}
	pay(t, r, inv.ID, D(2027, 1, 5), inv.Value, D(2027, 3, 26)) // paid before day 180, typed in late
	p := period(Evaluate(r, D(2027, 3, 26)), "2027-02")
	if !p.Changed || p.Difference.Reversal.IGST != -1800000 {
		t.Fatalf("want a change of -18,000.00 against the filed figure, got %+v", p.Difference)
	}
	if _, err := r.MarkFiled("2027-02", D(2027, 3, 20), D(2027, 3, 26), now); err == nil {
		t.Fatal("a period cannot be filed twice")
	}
}

func TestFilingGuards(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	example(r)
	if _, err := r.MarkFiled("2027-02", D(2027, 2, 20), D(2027, 3, 25), now); err == nil {
		t.Error("cannot file before the period ends")
	}
	if _, err := r.MarkFiled("2027-02", D(2027, 3, 30), D(2027, 3, 25), now); err == nil {
		t.Error("cannot be filed in the future")
	}
	if _, err := r.MarkFiled("2027-01Q", D(2027, 4, 20), D(2027, 4, 25), now); err == nil {
		t.Error("a quarter key for a monthly filer must be refused")
	}
	if _, err := r.MarkFiled("2027-02", D(2027, 3, 20), D(2027, 3, 25), now); err != nil {
		t.Fatal(err)
	}
	if err := r.WithdrawFiling("2027-02", "", now); err == nil {
		t.Error("a withdrawal needs a reason")
	}
	if err := r.WithdrawFiling("2027-02", "marked by mistake", now); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.CurrentFiling("2027-02"); ok {
		t.Error("withdrawn filing still stands")
	}
	if len(r.Filings) != 2 {
		t.Error("the withdrawal must be a new entry, the original kept")
	}
}

// Trap 16: corrections give the same answer whatever order they sit in.
func TestCorrectionsAreOrderIndependent(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	today := D(2027, 3, 1)
	p1 := pay(t, r, inv.ID, D(2026, 9, 1), 5000000, today)
	if _, err := r.RecordPayment(Payment{Supersedes: p1.ID, PaidOn: D(2026, 9, 1), Amount: 3000000}, today, now); err == nil {
		t.Fatal("a correction without a reason must be refused")
	}
	if _, err := r.RecordPayment(Payment{Supersedes: p1.ID, PaidOn: D(2026, 9, 1), Amount: 3000000, Note: "typo"}, today, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecordPayment(Payment{Supersedes: p1.ID, PaidOn: D(2026, 9, 1), Amount: 1, Note: "again"}, today, now); err == nil {
		t.Fatal("an entry already corrected must not be corrected twice")
	}
	pay(t, r, inv.ID, D(2027, 2, 10), 2000000, today)
	in := Evaluate(r, today).Invoices[0]
	r.Payments[0], r.Payments[1], r.Payments[2] = r.Payments[2], r.Payments[0], r.Payments[1]
	out := Evaluate(r, today).Invoices[0]
	if in.Reversal != out.Reversal || in.PaidBy180 != 3000000 || out.PaidBy180 != 3000000 || len(out.Reclaims) != 1 || in.Reclaims[0].Amount != out.Reclaims[0].Amount {
		t.Fatalf("in order %+v / shuffled %+v", in, out)
	}
	if len(r.Payments) != 3 {
		t.Fatal("the original entry must be kept")
	}
}

func TestPaymentGuards(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	today := D(2027, 3, 1)
	bad := []Payment{
		{Invoice: inv.ID, PaidOn: D(2027, 3, 2), Amount: 100},      // future
		{Invoice: inv.ID, Amount: 100},                             // no date
		{Invoice: inv.ID, PaidOn: D(2027, 1, 1), Amount: 0},        // nil
		{Invoice: "nope", PaidOn: D(2027, 1, 1), Amount: 100},      // no invoice
		{Invoice: inv.ID, PaidOn: D(2027, 1, 1), Amount: 11800001}, // more than the invoice
	}
	for i, p := range bad {
		if _, err := r.RecordPayment(p, today, now); err == nil {
			t.Errorf("case %d: %+v should be refused", i, p)
		}
	}
	p := pay(t, r, inv.ID, D(2027, 1, 1), 100, today)
	if err := r.RemoveInvoice(inv.ID); err == nil {
		t.Error("an invoice with a payment standing must not be removable")
	}
	if _, err := r.RecordPayment(Payment{Supersedes: p.ID, PaidOn: D(2027, 1, 1), Amount: 0, Note: "wrong invoice"}, today, now); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveInvoice(inv.ID); err != nil {
		t.Errorf("once voided it can be removed: %v", err)
	}
}

// Risk 6: still counting is never shown as safe; credit at risk is stated.
func TestCountingShowsCreditAtRisk(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	inv := example(r)
	rep := Evaluate(r, D(2026, 12, 20))
	x := result(rep, inv.ID)
	if x.Status != StatusCounting || x.DaysLeft != 22 || x.AtRisk.IGST != 1800000 || !x.Reversal.IsZero() {
		t.Fatalf("%+v", x)
	}
	var found bool
	for _, e := range rep.Calendar {
		if e.Kind == "day180" && e.Date == D(2027, 1, 11) {
			found = true
		}
	}
	if !found {
		t.Fatal("a day 180 within 30 days must be on the calendar")
	}
}

func TestCalendarHasYearlyDates(t *testing.T) {
	r := confirmed(Monthly, 20, FromDay181)
	example(r) // FY 2026-27
	cal := Evaluate(r, D(2027, 1, 1)).Calendar
	var a, b bool
	for _, e := range cal {
		a = a || (e.Kind == "rule37a" && e.Date == D(2027, 9, 30))
		b = b || (e.Kind == "sec16-4" && e.Date == D(2027, 11, 30))
	}
	if !a || !b {
		t.Fatalf("yearly dates missing: %+v", cal)
	}
}

func TestInvoiceKeyMatchesLookAlikes(t *testing.T) {
	a := InvoiceKey("27aapfu0939f1zv", "", "SM/001", D(2026, 7, 15))
	b := InvoiceKey("27AAPFU0939F1ZV", "", "sm - 001", D(2026, 9, 1))
	c := InvoiceKey("27AAPFU0939F1ZV", "", "SM/001", D(2027, 7, 15)) // next financial year
	if a != b || a == c {
		t.Fatalf("%s %s %s", a, b, c)
	}
}

// Review: the docs page's worked example says the tests check its figures. This
// runs it exactly: ₹2,36,000 invoice of 10 June 2026, ₹18,000 CGST + ₹18,000
// SGST taken in the June return filed 20 July; ₹1,00,000 paid 15 August and
// ₹36,000 on 28 December 2026.
func TestDocsWorkedExample(t *testing.T) {
	today := D(2027, 1, 5)
	r := confirmed(Monthly, 20, FromCreditTaken)
	inv := Invoice{Supplier: "Example Traders", Number: "ET/9", Date: D(2026, 6, 10), Value: 23600000,
		ITC: Heads{CGST: 1800000, SGST: 1800000}, CreditTaken: D(2026, 7, 20)}
	inv.ID = InvoiceKey(inv.GSTIN, inv.Supplier, inv.Number, inv.Date)
	r.Invoices = append(r.Invoices, inv)
	pay(t, r, inv.ID, D(2026, 8, 15), 10000000, today)
	pay(t, r, inv.ID, D(2026, 12, 28), 3600000, today)
	x := result(Evaluate(r, today), inv.ID)
	if !x.Day180.Equal(D(2026, 12, 7)) || x.Unpaid180 != 13600000 || x.Reversal.CGST != 1037288 || x.Reversal.SGST != 1037288 {
		t.Fatalf("day 180 %v, unpaid %v, reversal %+v", x.Day180, x.Unpaid180, x.Reversal)
	}
	if x.ReversalPeriod.Key() != "2027-01" || !x.ReversalDue.Equal(D(2027, 2, 20)) {
		t.Fatalf("reversal in %s due %v", x.ReversalPeriod.Key(), x.ReversalDue)
	}
	if x.Interest.Days != 215 || x.Interest.Amount.CGST != 109981 || x.Interest.Amount.Total() != 219962 {
		t.Fatalf("interest %d days %+v", x.Interest.Days, x.Interest.Amount)
	}
	if len(x.Reclaims) != 1 || x.Reclaims[0].Period.Key() != "2027-01" || !x.Reclaims[0].Deferred || x.Reclaims[0].Amount.CGST != 274576 {
		t.Fatalf("re-claims %+v", x.Reclaims)
	}
	for basis, days := range map[Basis]int{FromDay181: 75, OnlyIfLate: 0} {
		r.Settings.Basis = basis
		if d := result(Evaluate(r, today), inv.ID).Interest.Days; d != days {
			t.Errorf("%s: %d days, want %d", basis, d, days)
		}
	}
}
