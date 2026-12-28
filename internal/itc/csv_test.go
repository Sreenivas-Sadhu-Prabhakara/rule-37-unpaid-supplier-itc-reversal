package itc

import (
	"bytes"
	"strings"
	"testing"
)

const goodCSV = `Supplier GSTIN,Supplier name,Invoice no,Invoice date,Invoice value,IGST,CGST,SGST,Cess,Credit taken on,Reverse charge,Amount paid,Payment date
27AAPFU0939F1ZV,Sundar Metals,SM/001,15-07-2026,"1,18,000.00",18000,0,0,0,20-08-2026,N,50000,01-09-2026
29AABCU9603R1ZM,Nandi Hardware,NH-0045,24/11/2026,"118,000",0,9000,9000,0,20-12-2026,,,
24AACCG0527D1ZY,Ganga Transport,GT/900,15-07-2026,52500,2500,0,0,0,,Y,,
`

func TestImportReadsARegister(t *testing.T) {
	r := New()
	res := r.Import(strings.NewReader(goodCSV), D(2027, 1, 1), now)
	if len(res.Errors) != 0 || res.Added != 3 || res.Payments != 1 {
		t.Fatalf("%+v", res)
	}
	inv := r.Invoices[1]
	if inv.Value != 11800000 || inv.ITC.CGST != 900000 || !inv.Date.Equal(D(2026, 11, 24)) || !inv.CreditTaken.Equal(D(2026, 12, 20)) {
		t.Errorf("row 2 read as %+v", inv)
	}
	if r.Invoices[2].Exclusion != ReverseCharge {
		t.Error("Y in Reverse charge must exclude the invoice")
	}
	if p := r.EffectivePayments(); len(p) != 1 || p[0].Amount != 5000000 || !p[0].PaidOn.Equal(D(2026, 9, 1)) {
		t.Errorf("payments %+v", p)
	}
	// The same file again changes nothing and says so.
	again := r.Import(strings.NewReader(goodCSV), D(2027, 1, 1), now)
	if len(again.Errors) != 0 || again.Added != 0 || again.Unchanged != 3 || len(again.Notes) != 1 || len(r.Payments) != 1 {
		t.Fatalf("re-import %+v, payments %d", again, len(r.Payments))
	}
}

// Risk 5: one bad row means nothing is imported, and every bad row is named.
func TestImportIsAllOrNothing(t *testing.T) {
	bad := goodCSV +
		"27AAPFU0939F1ZV,Sundar Metals,SM/002,15-07-2026,\"1,5\",18000,0,0,0,,N,,\n" + // malformed comma
		"27AAPFU0939F1ZV,Sundar Metals,SM/003,31-04-2026,1000,100,0,0,0,,N,,\n" + // no such date
		"27AAPFU0939F1ZV,Sundar Metals,sm 001,20-07-2026,1000,100,0,0,0,,N,,\n" + // same as SM/001
		"27AAPFU0939F1ZV,Sundar Metals,SM/004,15-07-2026,1000,100,0,0,0,,N,500,\n" + // paid with no date
		"27AAPFU0939F1ZV,Sundar Metals,SM/005,15-07-2026,1000,2000,0,0,0,,N,,\n" + // credit > value
		"BADGSTIN,Sundar Metals,SM/006,15-07-2026,1000,100,0,0,0,,maybe,,\n" // bad GSTIN, bad flag
	r := New()
	res := r.Import(strings.NewReader(bad), D(2027, 1, 1), now)
	if res.Added != 0 || len(r.Invoices) != 0 || len(r.Payments) != 0 {
		t.Fatalf("a file with bad rows imported something: %+v", res)
	}
	if len(res.Errors) != 6 {
		t.Fatalf("want 6 errors, got %d: %v", len(res.Errors), res.Errors)
	}
	for i, want := range []string{"line 5", "line 6", "line 7: invoice \"sm 001\" is the same invoice as line 2", "line 8", "line 9", "line 10"} {
		if !strings.HasPrefix(res.Errors[i], want) {
			t.Errorf("error %d = %q, want it to start %q", i, res.Errors[i], want)
		}
	}
	if !strings.Contains(res.Errors[0], `"1,5"`) {
		t.Errorf("the message must quote what was typed: %s", res.Errors[0])
	}
}

func TestImportRefusesAChangedInvoice(t *testing.T) {
	r := New()
	r.Import(strings.NewReader(goodCSV), D(2027, 1, 1), now)
	changed := strings.Replace(goodCSV, `"118,000"`, `"1,20,000"`, 1)
	res := r.Import(strings.NewReader(changed), D(2027, 1, 1), now)
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "invoice value") || r.Invoices[1].Value != 11800000 {
		t.Fatalf("%+v", res)
	}
}

func TestImportRefusesFilesItCannotUse(t *testing.T) {
	for name, src := range map[string]string{
		"empty":         "",
		"heading only":  "Invoice no,Invoice date,Invoice value,IGST\n",
		"no date":       "Invoice no,Invoice value,IGST\n1,100,18\n",
		"no credit":     "Invoice no,Invoice date,Invoice value\n1,01-01-2026,100\n",
		"broken quotes": "Invoice no,Invoice date,Invoice value,IGST\n\"1,01-01-2026,100,18\n",
	} {
		if res := New().Import(strings.NewReader(src), D(2027, 1, 1), now); len(res.Errors) == 0 {
			t.Errorf("%s: imported without complaint: %+v", name, res)
		}
	}
}

func TestTemplateHeadingsAllMap(t *testing.T) {
	src := Template + "27AAPFU0939F1ZV,A,1,01-01-2026,1000,100,0,0,0,,N,N,0,,\n"
	if res := New().Import(strings.NewReader(src), D(2027, 1, 1), now); len(res.Errors) != 0 || res.Added != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestExportsCarryTheDraftStampAndRupeeRounding(t *testing.T) {
	r := New()
	r.Import(strings.NewReader(goodCSV), D(2027, 1, 1), now)
	rep := Evaluate(r, D(2027, 3, 25))
	var b bytes.Buffer
	if err := ExportGSTR3B(&b, rep); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"DRAFT", "Table 4(B)(2) ITC reversed (rule 37)", "10372.88", "10373.00", "Feb 2027"} {
		if !strings.Contains(out, want) {
			t.Errorf("GSTR-3B export lacks %q:\n%s", want, out)
		}
	}
	b.Reset()
	if err := ExportInvoices(&b, rep); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "2027-01-11") || !strings.Contains(b.String(), "reverse-charge") && !strings.Contains(b.String(), "excluded") {
		t.Errorf("invoice export:\n%s", b.String())
	}
}
