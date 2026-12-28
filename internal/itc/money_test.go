package itc

import (
	"testing"
	"time"
)

func TestParseRupeesAcceptsBothGroupings(t *testing.T) {
	cases := map[string]Paise{
		"118000": 11800000, "1,18,000": 11800000, "118,000": 11800000, "1,18,000.50": 11800050,
		"12,34,56,789": 123456789 * 100, "1,234,567.8": 123456780, "Rs. 500": 50000, "₹ 0.05": 5, "": 0, " 42 ": 4200,
	}
	for in, want := range cases {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: a comma that is not a thousands separator must be refused, never stripped.
func TestParseRupeesRefusesMalformedCommas(t *testing.T) {
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1,0000", "12,3456", "1.234", "-500", "1,18,000.505", "5e3", "1 000", "abc"} {
		if v, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) = %d, want an error", in, v)
		}
	}
}

func TestMulDivRoundsHalfAwayFromZero(t *testing.T) {
	cases := []struct {
		a         Paise
		num, den  int64
		want      Paise
		situation string
	}{
		{1800000, 6800000, 11800000, 1037288, "18,000 x 68,000 / 1,18,000 = 10,372.881"},
		{5, 1, 2, 3, "2.5 goes up"},
		{-5, 1, 2, -3, "-2.5 goes away from zero"},
		{7, 1, 3, 2, "2.33 goes down"},
		{1 << 60, 1000, 1000, 1 << 60, "no overflow in the product"},
	}
	for _, c := range cases {
		if got := MulDiv(c.a, c.num, c.den); got != c.want {
			t.Errorf("%s: got %d want %d", c.situation, got, c.want)
		}
	}
}

func TestSection170RupeeRounding(t *testing.T) {
	cases := map[Paise]Paise{1037288: 1037300, 1037249: 1037200, 1037250: 1037300, 49: 0, 50: 100, -150: -200}
	for in, want := range cases {
		if got := in.Rupees(); got != want {
			t.Errorf("%d.Rupees() = %d want %d", in, got, want)
		}
	}
}

func TestPaiseStringIndianGrouping(t *testing.T) {
	cases := map[Paise]string{11800000: "1,18,000.00", 5: "0.05", 1234567890: "1,23,45,678.90", -100000: "-1,000.00", 99900: "999.00"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("%d -> %q want %q", in, got, want)
		}
	}
}

func TestParseDateIsDayFirstAndStrict(t *testing.T) {
	ok := map[string]Date{
		"2026-07-15": D(2026, 7, 15), "15-07-2026": D(2026, 7, 15), "05/02/2027": D(2027, 2, 5),
		"5.2.2027": D(2027, 2, 5), "15-Jul-2026": D(2026, 7, 15),
	}
	for in, want := range ok {
		got, err := ParseDate(in)
		if err != nil || !got.Equal(want) {
			t.Errorf("ParseDate(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	// 02/05/2027 is 2 May, not 5 February.
	if got, _ := ParseDate("02/05/2027"); got.Month() != time.May {
		t.Errorf("02/05/2027 read as %v: slashes must be read day first", got)
	}
	for _, in := range []string{"31-04-2026", "15-07-26", "07/15/2026", "2026/07/15x", "yesterday"} {
		if d, err := ParseDate(in); err == nil {
			t.Errorf("ParseDate(%q) = %v, want an error", in, d)
		}
	}
}

func TestPeriods(t *testing.T) {
	m := PeriodOf(D(2027, 1, 11), Monthly)
	if m.Next().Key() != "2027-02" || m.Next().Due(20) != D(2027, 3, 20) {
		t.Fatalf("monthly: %v next %v due %v", m, m.Next(), m.Next().Due(20))
	}
	q := PeriodOf(D(2027, 1, 11), Quarterly)
	if q.Key() != "2027-01Q" || q.Next().Key() != "2027-04Q" || q.Next().Due(24) != D(2027, 7, 24) || q.Next().Label() != "Apr–Jun 2027" {
		t.Fatalf("quarterly: %v next %v due %v", q, q.Next(), q.Next().Due(24))
	}
	if PeriodOf(D(2026, 12, 31), Quarterly).Next().Key() != "2027-01Q" {
		t.Fatal("Oct–Dec must be followed by Jan–Mar of the next year")
	}
	for _, k := range []string{"2027-02", "2027-01Q", "2026-10Q"} {
		p, err := ParsePeriodKey(k)
		if err != nil || p.Key() != k {
			t.Errorf("round trip %q: %v %v", k, p, err)
		}
	}
	for _, k := range []string{"2027-13", "2027-02Q", "Feb"} {
		if _, err := ParsePeriodKey(k); err == nil {
			t.Errorf("ParsePeriodKey(%q) should fail", k)
		}
	}
}
