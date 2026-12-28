package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/rule-37-unpaid-supplier-itc-reversal/internal/itc"
)

const register = "Supplier GSTIN,Supplier name,Invoice no,Invoice date,Invoice value,IGST,CGST,SGST,Cess,Credit taken on\n" +
	"27AAPFU0939F1ZV,Sundar Metals,SM/001,15-07-2026,\"1,18,000.00\",18000,0,0,0,20-08-2026\n"

func newTestServer(t *testing.T, today time.Time) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	s := NewServer(st, ui)
	s.now = func() time.Time { return today }
	return s, path
}

func call(t *testing.T, s *Server, method, path, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v\n%s", method, path, err, rec.Body.String())
		}
	}
	return rec.Code
}

func state(t *testing.T, s *Server) stateResponse {
	var st stateResponse
	if code := call(t, s, "GET", "/api/state", "", &st); code != 200 {
		t.Fatalf("state %d", code)
	}
	return st
}

// The whole job through the API: import, part payment, the February entry,
// confirm settings, mark filed, then a late back-dated payment shows a change.
func TestMainJobThroughTheAPI(t *testing.T) {
	s, path := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	var imp itc.ImportResult
	if code := call(t, s, "POST", "/api/import", register, &imp); code != 200 || imp.Added != 1 {
		t.Fatalf("import %d %+v", code, imp)
	}
	id := state(t, s).Report.Invoices[0].ID
	body := `{"invoice":"` + id + `","paidOn":"2026-09-01","amount":"50,000","ref":"UTR1","note":""}`
	if code := call(t, s, "POST", "/api/payment", body, nil); code != 200 {
		t.Fatalf("payment %d", code)
	}
	st := state(t, s)
	if !st.Report.Draft || len(st.Report.Periods) != 1 || st.Report.Periods[0].Reversal.IGST != 1037288 {
		t.Fatalf("report %+v", st.Report.Periods)
	}
	var e map[string]string
	if code := call(t, s, "POST", "/api/filing", `{"period":"2027-02","filedOn":"2027-03-20"}`, &e); code != 400 || !strings.Contains(e["error"], "confirm") {
		t.Fatalf("filing a draft: %d %v", code, e)
	}
	settings := `{"frequency":"monthly","dueDay":20,"rate":"18","basis":"day-181","confirmed":{"frequency":true,"dueDay":true,"rate":true,"basis":true}}`
	if code := call(t, s, "PUT", "/api/settings", settings, nil); code != 200 {
		t.Fatalf("settings %d", code)
	}
	if code := call(t, s, "POST", "/api/filing", `{"period":"2027-02","filedOn":"2027-03-20"}`, nil); code != 200 {
		t.Fatalf("filing %d", code)
	}
	p := state(t, s).Report.Periods[0]
	if p.Filing == nil || p.Changed || p.Interest.IGST != 34785 {
		t.Fatalf("filed period %+v", p)
	}
	// Restart: everything is still there.
	st2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	s2 := NewServer(st2, ui)
	s2.now = s.now
	if got := state(t, s2); len(got.Payments) != 1 || len(got.Filings) != 1 || !got.Settings.Confirmed["rate"] {
		t.Fatalf("after restart %+v", got)
	}
	// A further payment, back-dated into the window, is flagged against the filed return.
	call(t, s2, "POST", "/api/payment", `{"invoice":"`+id+`","paidOn":"2027-01-10","amount":"68000","ref":"","note":"found late"}`, nil)
	if p := state(t, s2).Report.Periods[0]; !p.Changed || p.Difference.Reversal.IGST != -1037288 {
		t.Fatalf("want a change against the filed figure: %+v", p)
	}
}

func TestImportErrorsSaveNothing(t *testing.T) {
	s, path := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	var res itc.ImportResult
	bad := register + "27AAPFU0939F1ZV,Sundar Metals,SM/002,15-07-2026,\"80,50\",18,0,0,0,\n"
	if code := call(t, s, "POST", "/api/import", bad, &res); code != 422 || len(res.Errors) != 1 {
		t.Fatalf("%d %+v", code, res)
	}
	if len(state(t, s).Report.Invoices) != 0 {
		t.Fatal("a refused import left invoices behind")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused import wrote the data file")
	}
}

func TestBadInputsAreRefused(t *testing.T) {
	s, _ := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	call(t, s, "POST", "/api/import", register, nil)
	id := state(t, s).Report.Invoices[0].ID
	for name, c := range map[string]struct{ method, path, body string }{
		"comma amount":     {"POST", "/api/payment", `{"invoice":"` + id + `","paidOn":"2027-01-01","amount":"1,5"}`},
		"future payment":   {"POST", "/api/payment", `{"invoice":"` + id + `","paidOn":"2027-03-26","amount":"5"}`},
		"no invoice":       {"POST", "/api/payment", `{"invoice":"","paidOn":"2027-01-01","amount":"5"}`},
		"unknown field":    {"POST", "/api/payment", `{"invoice":"` + id + `","paidOn":"2027-01-01","amount":"5","x":1}`},
		"quarterly day 20": {"PUT", "/api/settings", `{"frequency":"quarterly","dueDay":20,"rate":"18","basis":"day-181","confirmed":{}}`},
		"bad basis":        {"PUT", "/api/settings", `{"frequency":"monthly","dueDay":20,"rate":"18","basis":"Choose","confirmed":{}}`},
		"empty rate":       {"PUT", "/api/settings", `{"frequency":"monthly","dueDay":20,"rate":"","basis":"day-181","confirmed":{}}`},
		"remove unknown":   {"DELETE", "/api/invoice?id=nope", ""},
	} {
		if code := call(t, s, c.method, c.path, c.body, nil); code != 400 {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	s, _ := newTestServer(t, time.Now())
	req := httptest.NewRequest("POST", "/api/import", strings.NewReader(register))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(state(t, s).Report.Invoices) != 0 {
		t.Fatalf("%d", rec.Code)
	}
}

func TestExportsAndPageAreServed(t *testing.T) {
	s, _ := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	call(t, s, "POST", "/api/import", register, nil)
	for _, path := range []string{"/", "/assets/app.js", "/api/gstr3b.csv", "/api/invoices.csv", "/api/template.csv"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("%s: %d", path, rec.Code)
		}
		if strings.HasSuffix(path, "gstr3b.csv") && !strings.Contains(rec.Body.String(), "DRAFT") {
			t.Errorf("unconfirmed export must say DRAFT")
		}
	}
}

func TestDamagedDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty": "", "cut off": `{"settings":{"frequency":"mon`, "not json": "hello"} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "")+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s data file opened as a register", name)
		}
	}
}

func TestFailedSaveChangesNothingInMemory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	st, err := OpenStore(filepath.Join(dir, "r.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // the folder is now a file: every save fails
		t.Fatal(err)
	}
	err = st.Write(func(r *itc.Register) error { r.Settings.DueDay = 7; return nil })
	var due int
	st.Read(func(r *itc.Register) { due = r.Settings.DueDay })
	if err == nil || due != itc.MonthlyDueDay {
		t.Fatalf("a failed save left due day %d in memory (err %v)", due, err)
	}
}

// Review: on a new, empty register the state sent "calendar": null, so the page
// threw "Cannot read properties of null" on first launch and never drew Settings.
func TestEmptyRegisterSendsNoNullLists(t *testing.T) {
	s, _ := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	var raw struct {
		Report map[string]json.RawMessage `json:"report"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"invoices", "periods", "calendar"} {
		if v := string(raw.Report[k]); v != "[]" {
			t.Errorf("empty register: report.%s = %s, want []", k, v)
		}
	}
}

// Review: a data file that is JSON but not this tool's register (null, or
// another tool's file given by mistake) opened as an empty register, and the
// first save then overwrote it. One with an impossible invoice (value 0) opened
// and showed it as paid in time, so nothing reversed.
func TestForeignOrImpossibleDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	bad := map[string]string{
		"null":           "null",
		"another tool's": `{"permits":[{"name":"FSSAI licence","expires":"2027-01-01"}]}`,
		"value 0":        `{"settings":{"frequency":"monthly","dueDay":20,"rateBP":1800,"basis":"credit-taken","confirmed":{}},"invoices":[{"id":"x","supplier":"S","number":"A1","date":"2026-01-01","value":0,"itc":{"igst":10000,"cgst":0,"sgst":0,"cess":0}}]}`,
		"bad basis":      `{"settings":{"frequency":"monthly","dueDay":20,"rateBP":1800,"basis":"whenever","confirmed":{}}}`,
	}
	for name, content := range bad {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "")+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s data file opened as a register", name)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("%s data file was changed", name)
		}
	}
	// A file this tool saved still opens.
	s, path := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	if code := call(t, s, "POST", "/api/import", register, nil); code != 200 {
		t.Fatalf("import %d", code)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("the tool's own file was refused: %v", err)
	}
}

// Review: income-tax or GST TDS deducted from a payment is not counted as paid
// unless the user includes it, and no source settles whether it counts. The
// payment form must say so where the amount is typed.
func TestPaymentFormRaisesTDS(t *testing.T) {
	s, _ := newTestServer(t, time.Date(2027, 3, 25, 9, 0, 0, 0, time.Local))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	page := rec.Body.String()
	i := strings.Index(page, `id="pay-amount"`)
	if i < 0 || !strings.Contains(page[i:i+1200], "TDS") || !strings.Contains(page[i:i+1200], "not settled") {
		t.Error("the payment amount field does not raise TDS as an unsettled question")
	}
}
