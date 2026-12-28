package itc

import "fmt"

// Every statutory figure the tool uses is in this file, with where it comes
// from. The ones a filer can change are in Settings and must each be confirmed
// by the operator before a return period can be marked filed; until then every
// GSTR-3B working paper is stamped DRAFT.

const (
	// PaymentWindowDays: the second proviso to CGST section 16(2) and rule
	// 37(1) — the supplier must be paid within 180 days from the date of issue
	// of the invoice. Rule 37 as substituted w.e.f. 1 October 2022 by
	// Notification 19/2022-CT and amended by Notification 26/2022-CT.
	// Source: https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter5/rule37_v1.00.html
	// Counting convention (not in the rule): "from" excludes the invoice date
	// (General Clauses Act 1897, s.9), so day 180 = invoice date + 180 days.
	PaymentWindowDays = 180

	// DefaultRateBP: CGST section 50 interest, 18% a year (1800 basis points).
	// Source: law check of 22 December 2026, https://taxgst.in/november-gstr-3b-due-20-december-2026/
	DefaultRateBP = 1800

	// DaysInYear: section 50 interest is worked per day on a 365-day year
	// (the formula in rule 88B uses days/365).
	DaysInYear = 365

	// MonthlyDueDay: GSTR-3B of a monthly filer is due on the 20th of the
	// following month. Source: https://tutorial.gst.gov.in/userguide/returns/GSTR3B.htm
	MonthlyDueDay = 20

	// WarnDays: invoices whose day 180 is this close are listed as coming up.
	// A convention of this tool, not a rule.
	WarnDays = 30
)

// Frequency is how often the business files GSTR-3B.
type Frequency string

const (
	Monthly   Frequency = "monthly"
	Quarterly Frequency = "quarterly" // the QRMP scheme
)

// Basis is the date interest is counted from. The law check of 22 December
// 2026 found no official ruling on it: rule 37(1) says only "along with
// interest payable thereon under section 50". So the operator chooses, and the
// choice is shown beside every interest figure.
type Basis string

const (
	// FromCreditTaken counts from the day the credit was taken (or used, if
	// later — section 50(3) charges wrongly availed credit once it is used).
	FromCreditTaken Basis = "credit-taken"
	// FromDay181 counts from the day after the 180 days run out.
	FromDay181 Basis = "day-181"
	// OnlyIfLate charges nothing on a reversal made in the right return, and
	// counts from the day after that return fell due when it was not.
	OnlyIfLate Basis = "only-if-late"
)

// BasisLabel explains each basis in the words the interface uses.
var BasisLabel = map[Basis]string{
	FromCreditTaken: "From the date the credit was taken (enter the date it was used, if later)",
	FromDay181:      "From day 181, the day after the 180 days ran out",
	OnlyIfLate:      "Only if the reversal is made late: from the day after that return fell due",
}

// Settings are the figures a filer may change. Confirmed records which ones
// the operator has checked against current rules; changing a value un-checks it.
type Settings struct {
	Frequency Frequency       `json:"frequency"`
	DueDay    int             `json:"dueDay"`
	RateBP    int64           `json:"rateBP"`
	Basis     Basis           `json:"basis"`
	Confirmed map[string]bool `json:"confirmed"`
}

// SettingKeys are the figures that must each be confirmed.
var SettingKeys = []string{"frequency", "dueDay", "rate", "basis"}

// DefaultSettings: monthly filing, due on the 20th, 18% from the date credit
// was taken — nothing confirmed.
func DefaultSettings() Settings {
	return Settings{Frequency: Monthly, DueDay: MonthlyDueDay, RateBP: DefaultRateBP, Basis: FromCreditTaken, Confirmed: map[string]bool{}}
}

// Validate refuses settings the engine cannot use.
func (s Settings) Validate() error {
	switch s.Frequency {
	case Monthly:
		if s.DueDay < 1 || s.DueDay > 28 {
			return fmt.Errorf("due day %d: give a day from 1 to 28", s.DueDay)
		}
	case Quarterly:
		// rule 61 as notified: the 22nd or the 24th by State. The tool does not
		// guess which list a State is on.
		if s.DueDay != 22 && s.DueDay != 24 {
			return fmt.Errorf("a quarterly (QRMP) GSTR-3B is due on the 22nd or the 24th depending on your State: choose the one that applies to you")
		}
	default:
		return fmt.Errorf("filing frequency %q: choose monthly or quarterly", s.Frequency)
	}
	if s.RateBP < 0 || s.RateBP > 2400 {
		return fmt.Errorf("interest rate: give 0%% to 24%% a year (section 50 caps the notifiable rate at 24%%)")
	}
	if _, ok := BasisLabel[s.Basis]; !ok {
		return fmt.Errorf("interest start %q: choose one of the three listed", s.Basis)
	}
	return nil
}

// Unconfirmed lists the settings the operator has not yet checked.
func (s Settings) Unconfirmed() []string {
	var out []string
	for _, k := range SettingKeys {
		if !s.Confirmed[k] {
			out = append(out, k)
		}
	}
	return out
}

// Apply takes new values and keeps a confirmation only where the value did
// not change, so a figure can never stay confirmed after it is edited.
func (s Settings) Apply(next Settings) Settings {
	changed := map[string]bool{
		"frequency": next.Frequency != s.Frequency,
		"dueDay":    next.DueDay != s.DueDay || next.Frequency != s.Frequency,
		"rate":      next.RateBP != s.RateBP,
		"basis":     next.Basis != s.Basis,
	}
	out := next
	out.Confirmed = map[string]bool{}
	for _, k := range SettingKeys {
		// A tick that was already there when the value changed is stale; a tick
		// given fresh in the same save as the new value confirms the new value.
		stale := changed[k] && s.Confirmed[k]
		out.Confirmed[k] = next.Confirmed[k] && !stale
	}
	return out
}
