// Package itc holds every rule of the tool as pure functions over values: the
// 180-day clock, the proportional reversal, the re-claim on payment, the
// interest and the GSTR-3B entry per return period. Nothing here reads a clock,
// a file or the network, so every figure is tested on fixed dates.
package itc

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Paise is an amount of Indian money in whole paise. Every amount in the tool
// is held this way: integers add exactly, binary floats do not.
type Paise int64

// Heads is a credit split across the four GST heads, in paise.
type Heads struct {
	IGST Paise `json:"igst"`
	CGST Paise `json:"cgst"`
	SGST Paise `json:"sgst"` // SGST or UTGST
	Cess Paise `json:"cess"`
}

// Total is the sum of the four heads.
func (h Heads) Total() Paise { return h.IGST + h.CGST + h.SGST + h.Cess }

// Add returns h + o head by head.
func (h Heads) Add(o Heads) Heads {
	return Heads{h.IGST + o.IGST, h.CGST + o.CGST, h.SGST + o.SGST, h.Cess + o.Cess}
}

// Sub returns h - o head by head.
func (h Heads) Sub(o Heads) Heads {
	return Heads{h.IGST - o.IGST, h.CGST - o.CGST, h.SGST - o.SGST, h.Cess - o.Cess}
}

// Map applies f to each head.
func (h Heads) Map(f func(Paise) Paise) Heads {
	return Heads{f(h.IGST), f(h.CGST), f(h.SGST), f(h.Cess)}
}

// IsZero reports whether every head is nil.
func (h Heads) IsZero() bool { return h == Heads{} }

// MulDiv returns a*num/den rounded half away from zero, computed in arbitrary
// precision so no product can overflow. den must not be zero.
func MulDiv(a Paise, num, den int64) Paise {
	if den == 0 {
		panic("itc.MulDiv: zero denominator")
	}
	p := new(big.Int).Mul(big.NewInt(int64(a)), big.NewInt(num))
	d := big.NewInt(den)
	neg := (p.Sign() < 0) != (d.Sign() < 0)
	p.Abs(p)
	d.Abs(d)
	q, r := new(big.Int).QuoRem(p, d, new(big.Int))
	if r.Lsh(r, 1).Cmp(d) >= 0 { // remainder at least half: round up
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return Paise(q.Int64())
}

// Rupees rounds to the nearest whole rupee in the manner of CGST section 170:
// fifty paise or more goes up, less than fifty paise is ignored. The result is
// still in paise.
func (p Paise) Rupees() Paise {
	neg := p < 0
	if neg {
		p = -p
	}
	r := (p + 50) / 100 * 100
	if neg {
		r = -r
	}
	return r
}

// String formats the amount the Indian way, with lakh and crore grouping:
// 118000.50 rupees prints as "1,18,000.50".
func (p Paise) String() string {
	sign := ""
	if p < 0 {
		sign = "-"
		p = -p
	}
	whole := strconv.FormatInt(int64(p/100), 10)
	frac := fmt.Sprintf("%02d", int64(p%100))
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		var groups []string
		for len(head) > 2 {
			groups = append([]string{head[len(head)-2:]}, groups...)
			head = head[:len(head)-2]
		}
		if head != "" {
			groups = append([]string{head}, groups...)
		}
		whole = strings.Join(groups, ",") + "," + tail
	}
	return sign + whole + "." + frac
}

var (
	plainAmount  = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)
	indianAmount = regexp.MustCompile(`^\d{1,2}(,\d{2})*,\d{3}(\.\d{1,2})?$`)
	intlAmount   = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.\d{1,2})?$`)
)

// ParseRupees reads a typed rupee amount into paise. A comma is accepted only
// as a well-formed thousands separator, in Indian (1,18,000) or international
// (118,000) grouping. Anything else — "1,5", "1,00,00", "80,50", three decimal
// places, a minus sign — is refused with a message quoting what was typed,
// because silently stripping commas turns 1,5 into fifteen rupees.
// A leading "Rs", "Rs." or "₹" and surrounding spaces are allowed; an empty
// string is nil.
func ParseRupees(s string) (Paise, error) {
	t := strings.TrimSpace(s)
	for _, pre := range []string{"₹", "Rs.", "Rs", "INR"} {
		if len(t) >= len(pre) && strings.EqualFold(t[:len(pre)], pre) {
			t = strings.TrimSpace(t[len(pre):])
			break
		}
	}
	if t == "" {
		return 0, nil
	}
	if !plainAmount.MatchString(t) && !indianAmount.MatchString(t) && !intlAmount.MatchString(t) {
		return 0, fmt.Errorf("%q is not an amount this tool can read: use digits with an optional decimal point and at most two decimals; commas only as thousands separators (1,18,000 or 118,000)", s)
	}
	t = strings.ReplaceAll(t, ",", "")
	whole, frac, _ := strings.Cut(t, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 15 {
		return 0, fmt.Errorf("%q is too large", s)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q: %v", s, err)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return Paise(w*100 + f), nil
}
