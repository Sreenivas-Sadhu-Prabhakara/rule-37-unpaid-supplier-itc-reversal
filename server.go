package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/rule-37-unpaid-supplier-itc-reversal/internal/itc"
)

// maxBodyBytes caps every request body. A purchase register of a few
// thousand invoices is well inside this.
const maxBodyBytes = 8 << 20

// Server wires the local web interface and the JSON API over one Store. All
// same-origin on the loopback address; no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time // the clock, read at every request so "today" is never stale
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/gstr3b.csv", s.handleExport("rule37-gstr3b-entries.csv", itc.ExportGSTR3B))
	s.mux.HandleFunc("GET /api/invoices.csv", s.handleExport("rule37-invoice-clock.csv", itc.ExportInvoices))
	s.mux.HandleFunc("GET /api/template.csv", s.handleTemplate)
	s.mux.HandleFunc("POST /api/import", s.handleImport)
	s.mux.HandleFunc("POST /api/payment", s.handlePayment)
	s.mux.HandleFunc("POST /api/filing", s.handleFiling)
	s.mux.HandleFunc("POST /api/filing/withdraw", s.handleWithdraw)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("DELETE /api/invoice", s.handleRemoveInvoice)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// Only this page may call the API: a page in another tab cannot post
	// payments or filings into somebody's register.
	if r.Method != http.MethodGet && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, http.StatusForbidden, errors.New("requests from other sites are refused"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() itc.Date { return itc.DateOf(s.now()) }

type stateResponse struct {
	DataFile    string            `json:"dataFile"`
	Settings    itc.Settings      `json:"settings"`
	BasisLabels map[string]string `json:"basisLabels"`
	Report      itc.Report        `json:"report"`
	Payments    []itc.Payment     `json:"payments"`
	Filings     []itc.Filing      `json:"filings"`
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	out := stateResponse{DataFile: s.store.Path(), BasisLabels: map[string]string{}, Payments: []itc.Payment{}, Filings: []itc.Filing{}}
	for k, v := range itc.BasisLabel {
		out.BasisLabels[string(k)] = v
	}
	s.store.Read(func(r *itc.Register) {
		out.Settings = r.Settings
		out.Report = itc.Evaluate(r, s.today())
		out.Payments = append(out.Payments, r.Payments...)
		out.Filings = append(out.Filings, r.Filings...)
	})
	if out.Report.Invoices == nil {
		out.Report.Invoices = []itc.InvoiceResult{}
	}
	if out.Report.Periods == nil {
		out.Report.Periods = []itc.PeriodEntry{}
	}
	if out.Report.Calendar == nil {
		out.Report.Calendar = []itc.Event{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExport(name string, export func(io.Writer, itc.Report) error) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		var rep itc.Report
		s.store.Read(func(r *itc.Register) { rep = itc.Evaluate(r, s.today()) })
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		if err := export(w, rep); err != nil {
			writeError(w, http.StatusInternalServerError, err)
		}
	}
}

func (s *Server) handleTemplate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="purchase-register-template.csv"`)
	_, _ = io.WriteString(w, itc.Template)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the file: %w", err))
		return
	}
	var res itc.ImportResult
	err = s.store.Write(func(reg *itc.Register) error {
		res = reg.Import(strings.NewReader(string(body)), s.today(), s.now())
		if len(res.Errors) > 0 {
			return errNothingSaved
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNothingSaved) {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	status := http.StatusOK
	if len(res.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, res)
}

var errNothingSaved = errors.New("nothing saved")

type paymentRequest struct {
	Invoice    string `json:"invoice"`
	PaidOn     string `json:"paidOn"`
	Amount     string `json:"amount"`
	Ref        string `json:"ref"`
	Note       string `json:"note"`
	Supersedes string `json:"supersedes"`
}

func (s *Server) handlePayment(w http.ResponseWriter, r *http.Request) {
	var req paymentRequest
	if !readJSON(w, r, &req) {
		return
	}
	on, err := itc.ParseDate(req.PaidOn)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amt, err := itc.ParseRupees(req.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var p itc.Payment
	err = s.store.Write(func(reg *itc.Register) error {
		var e error
		p, e = reg.RecordPayment(itc.Payment{Invoice: req.Invoice, PaidOn: on, Amount: amt, Ref: strings.TrimSpace(req.Ref),
			Note: strings.TrimSpace(req.Note), Supersedes: req.Supersedes}, s.today(), s.now())
		return e
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleFiling(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Period  string `json:"period"`
		FiledOn string `json:"filedOn"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	on, err := itc.ParseDate(req.FiledOn)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var f itc.Filing
	err = s.store.Write(func(reg *itc.Register) error {
		var e error
		f, e = reg.MarkFiled(req.Period, on, s.today(), s.now())
		return e
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Period string `json:"period"`
		Reason string `json:"reason"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	err := s.store.Write(func(reg *itc.Register) error {
		return reg.WithdrawFiling(req.Period, strings.TrimSpace(req.Reason), s.now())
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Frequency string          `json:"frequency"`
		DueDay    int             `json:"dueDay"`
		Rate      string          `json:"rate"` // percent a year, up to two decimals
		Basis     string          `json:"basis"`
		Confirmed map[string]bool `json:"confirmed"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	// A percent with two decimals is a count of basis points: "18" → 1800.
	bp, err := itc.ParseRupees(req.Rate)
	if err != nil || strings.TrimSpace(req.Rate) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("interest rate %q: give a percentage a year, such as 18", req.Rate))
		return
	}
	next := itc.Settings{Frequency: itc.Frequency(req.Frequency), DueDay: req.DueDay, RateBP: int64(bp), Basis: itc.Basis(req.Basis), Confirmed: req.Confirmed}
	if err := next.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	err = s.store.Write(func(reg *itc.Register) error {
		reg.Settings = reg.Settings.Apply(next)
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRemoveInvoice(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *itc.Register) error { return reg.RemoveInvoice(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the request: %w", err))
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
