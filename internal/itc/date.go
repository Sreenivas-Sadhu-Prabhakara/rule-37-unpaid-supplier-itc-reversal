package itc

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar date with no time of day and no zone. The zero value is
// "no date".
type Date struct{ t time.Time }

// D builds a date.
func D(y int, m time.Month, d int) Date { return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)} }

// DateOf takes the calendar date of a moment in its own location, so "today"
// is today where the tool is running.
func DateOf(t time.Time) Date { return D(t.Year(), t.Month(), t.Day()) }

// IsZero reports whether the date is unset.
func (d Date) IsZero() bool { return d.t.IsZero() }

// AddDays moves the date by n days.
func (d Date) AddDays(n int) Date { return Date{d.t.AddDate(0, 0, n)} }

// Sub is the number of days from o to d.
func (d Date) Sub(o Date) int { return int(d.t.Sub(o.t).Hours() / 24) }

// Before, After and Equal compare dates.
func (d Date) Before(o Date) bool { return d.t.Before(o.t) }
func (d Date) After(o Date) bool  { return d.t.After(o.t) }
func (d Date) Equal(o Date) bool  { return d.t.Equal(o.t) }

// Year, Month and Day give the parts.
func (d Date) Year() int         { return d.t.Year() }
func (d Date) Month() time.Month { return d.t.Month() }
func (d Date) Day() int          { return d.t.Day() }
func (d Date) String() string    { return d.ISO() }
func (d Date) ISO() string       { return d.t.Format("2006-01-02") }
func (d Date) Display() string   { return d.t.Format("02 Jan 2006") }
func lastOfMonth(y, m int) Date  { return D(y, time.Month(m)+1, 1).AddDays(-1) }
func fyLabel(start int) string   { return fmt.Sprintf("%d-%02d", start, (start+1)%100) }
func monthName(m int) string     { return time.Month(m).String()[:3] }
func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.ISO())
}

// UnmarshalJSON reads "YYYY-MM-DD" or null.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == nil || *s == "" {
		*d = Date{}
		return nil
	}
	t, err := time.Parse("2006-01-02", *s)
	if err != nil {
		return fmt.Errorf("date %q: want YYYY-MM-DD", *s)
	}
	*d = Date{t}
	return nil
}

// ParseDate reads a date as an Indian register writes it. ISO "2026-07-15" is
// read as written; anything with the day first — 15-07-2026, 15/07/2026,
// 15.07.2026 — is read day first, never month first. A two-digit year or a day
// that does not exist (31-04-2026) is refused rather than guessed.
func ParseDate(s string) (Date, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return Date{}, nil
	}
	if p, err := time.Parse("2006-01-02", t); err == nil {
		return Date{p}, nil
	}
	norm := strings.NewReplacer("/", "-", ".", "-").Replace(t)
	if p, err := time.Parse("2-1-2006", norm); err == nil {
		return Date{p}, nil
	}
	if p, err := time.Parse("2-Jan-2006", norm); err == nil {
		return Date{p}, nil
	}
	return Date{}, fmt.Errorf("%q is not a date this tool can read: use DD-MM-YYYY (day first) or YYYY-MM-DD, with a four-digit year", s)
}

// Period is a GSTR-3B tax period: a month for a monthly filer, a quarter for
// a filer under the quarterly (QRMP) scheme. Months gives its length.
type Period struct {
	Year   int `json:"year"`
	Month  int `json:"month"` // first month of the period
	Months int `json:"months"`
}

// PeriodOf is the tax period a date falls in. Quarters run Apr–Jun, Jul–Sep,
// Oct–Dec, Jan–Mar, which is how the quarterly scheme counts them.
func PeriodOf(d Date, freq Frequency) Period {
	if freq == Quarterly {
		return Period{d.Year(), (int(d.Month())-1)/3*3 + 1, 3}
	}
	return Period{d.Year(), int(d.Month()), 1}
}

// First and Last are the period's first and last days.
func (p Period) First() Date { return D(p.Year, time.Month(p.Month), 1) }
func (p Period) Last() Date  { return lastOfMonth(p.Year, p.Month+p.Months-1) }

// Next is the period immediately following.
func (p Period) Next() Period {
	f := p.First().t.AddDate(0, p.Months, 0)
	return Period{f.Year(), int(f.Month()), p.Months}
}

// Key identifies the period in data and URLs: "2027-02" or "2027-01Q".
func (p Period) Key() string {
	k := fmt.Sprintf("%04d-%02d", p.Year, p.Month)
	if p.Months == 3 {
		k += "Q"
	}
	return k
}

// Label is how the period reads in the interface: "Feb 2027" or "Jan–Mar 2027".
func (p Period) Label() string {
	if p.Months == 3 {
		return fmt.Sprintf("%s–%s %d", monthName(p.Month), monthName(p.Month+2), p.Year)
	}
	return fmt.Sprintf("%s %d", monthName(p.Month), p.Year)
}

// Due is the day the GSTR-3B for the period falls due: dueDay of the month
// after the period ends.
func (p Period) Due(dueDay int) Date {
	n := p.Next().First()
	return D(n.Year(), n.Month(), dueDay)
}

// ParsePeriodKey reverses Key.
func ParsePeriodKey(k string) (Period, error) {
	var p Period
	q := strings.HasSuffix(k, "Q")
	if _, err := fmt.Sscanf(strings.TrimSuffix(k, "Q"), "%04d-%02d", &p.Year, &p.Month); err != nil || p.Month < 1 || p.Month > 12 {
		return Period{}, fmt.Errorf("%q is not a return period", k)
	}
	p.Months = 1
	if q {
		if (p.Month-1)%3 != 0 {
			return Period{}, fmt.Errorf("%q is not a quarter", k)
		}
		p.Months = 3
	}
	return p, nil
}

// Before orders periods by their first day.
func (p Period) Before(o Period) bool { return p.First().Before(o.First()) }

func maxDate(a, b Date) Date {
	if a.After(b) {
		return a
	}
	return b
}

// fy is the year an Indian financial year starts in: April 2026 to March 2027 is 2026.
func (d Date) fy() int {
	if d.Month() >= time.April {
		return d.Year()
	}
	return d.Year() - 1
}
