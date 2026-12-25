// Package web wires SplitPot's server-rendered HTML UI (using Post/Redirect/Get)
// and JSON REST API onto a shared http.Handler backed by store.Store.
package web

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"example.com/splitpot/internal/ledger"
	"example.com/splitpot/internal/settle"
	"example.com/splitpot/internal/store"
)

// Server serves both human-facing HTML views and JSON API endpoints.
type Server struct {
	store          store.Store
	mux            *http.ServeMux
	tripTmpl       *template.Template
	settlementTmpl *template.Template
}

type pageData struct {
	PageTitle string
	Trip      ledger.Trip
	Plan      settle.Plan
	Flash     string
	ErrorMsg  string
	FormToken string
}

// NewServer compiles embedded templates and mounts all HTML and JSON routes.
func NewServer(st store.Store) (*Server, error) {
	funcs := template.FuncMap{
		"formatMoney": ledger.FormatMoney,
		"neg":         func(v int64) int64 { return -v },
	}

	tripTmpl, err := template.New("layout").Funcs(funcs).ParseFS(
		embeddedAssets, "templates/layout.html", "templates/trip.html",
	)
	if err != nil {
		return nil, fmt.Errorf("parse trip template: %w", err)
	}
	settlementTmpl, err := template.New("layout").Funcs(funcs).ParseFS(
		embeddedAssets, "templates/layout.html", "templates/settlement.html",
	)
	if err != nil {
		return nil, fmt.Errorf("parse settlement template: %w", err)
	}

	s := &Server{
		store:          st,
		mux:            http.NewServeMux(),
		tripTmpl:       tripTmpl,
		settlementTmpl: settlementTmpl,
	}
	s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	// Static assets scoped strictly under /static/ (templates/*.html remain private).
	s.mux.Handle("GET /static/", http.FileServerFS(embeddedAssets))

	// Server-rendered HTML UI routes (Post/Redirect/Get)
	s.mux.HandleFunc("GET /", s.handleHome)
	s.mux.HandleFunc("GET /trips/{id}", s.handleTripPage)
	s.mux.HandleFunc("POST /trips/{id}/expenses", s.handleTripExpenseForm)
	s.mux.HandleFunc("GET /trips/{id}/settlement", s.handleSettlementPage)
	s.mux.HandleFunc("POST /trips/{id}/repayments", s.handleRepaymentForm)
	s.mux.HandleFunc("POST /trips/{id}/lock", s.handleLockForm)

	// JSON API routes
	s.mux.HandleFunc("POST /api/trips", s.handleAPICreateTrip)
	s.mux.HandleFunc("GET /api/trips/{id}", s.handleAPIGetTrip)
	s.mux.HandleFunc("POST /api/trips/{id}/expenses", s.handleAPIAddExpense)
	s.mux.HandleFunc("GET /api/trips/{id}/settlement", s.handleAPIGetSettlement)
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	trips := s.store.ListTrips()
	if len(trips) == 0 {
		http.Error(w, "no trips created yet; POST /api/trips to create one", http.StatusNotFound)
		return
	}
	http.Redirect(w, r, tripPath(trips[0].ID), http.StatusSeeOther)
}

func (s *Server) handleTripPage(w http.ResponseWriter, r *http.Request) {
	trip, plan, ok := s.loadTripAndPlan(w, r.PathValue("id"), false)
	if !ok {
		return
	}
	s.renderPage(w, s.tripTmpl, pageData{
		PageTitle: trip.Name,
		Trip:      trip,
		Plan:      plan,
		Flash:     r.URL.Query().Get("flash"),
		ErrorMsg:  r.URL.Query().Get("err"),
		FormToken: rand.Text(),
	})
}

func (s *Server) handleTripExpenseForm(w http.ResponseWriter, r *http.Request) {
	if !allowSameOriginPost(w, r) {
		return
	}
	tripID := r.PathValue("id")
	dest := tripPath(tripID)
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, dest, "invalid form submission")
		return
	}

	expectedVer, err := parsePositiveVersion(r.FormValue("expected_version"))
	if err != nil {
		redirectWithErr(w, r, dest, err.Error())
		return
	}
	cur, err := ledger.ParseCurrency(r.FormValue("currency"))
	if err != nil {
		redirectWithErr(w, r, dest, err.Error())
		return
	}
	amtMinor, err := ledger.ParseMinor(r.FormValue("amount"), cur)
	if err != nil {
		redirectWithErr(w, r, dest, err.Error())
		return
	}

	participants := r.Form["participants"]
	shares := make([]ledger.ShareInput, 0, len(participants))
	for _, p := range participants {
		shares = append(shares, ledger.ShareInput{MemberID: p})
	}

	_, _, err = s.store.AddExpense(tripID, expectedVer, ledger.AddExpenseInput{
		IdempotencyKey: r.FormValue("idempotency_key"),
		Description:    r.FormValue("description"),
		PaidBy:         r.FormValue("paid_by"),
		AmountMinor:    amtMinor,
		Currency:       cur,
		Mode:           ledger.SplitEqual,
		Shares:         shares,
	})
	if err != nil {
		redirectWithErr(w, r, dest, humanError(err))
		return
	}
	redirectWithFlash(w, r, dest, "Expense added.")
}

func (s *Server) handleSettlementPage(w http.ResponseWriter, r *http.Request) {
	trip, plan, ok := s.loadTripAndPlan(w, r.PathValue("id"), false)
	if !ok {
		return
	}
	s.renderPage(w, s.settlementTmpl, pageData{
		PageTitle: trip.Name + " Settlement",
		Trip:      trip,
		Plan:      plan,
		Flash:     r.URL.Query().Get("flash"),
		ErrorMsg:  r.URL.Query().Get("err"),
	})
}

func (s *Server) handleRepaymentForm(w http.ResponseWriter, r *http.Request) {
	if !allowSameOriginPost(w, r) {
		return
	}
	tripID := r.PathValue("id")
	dest := tripPath(tripID) + "/settlement"
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, dest, "invalid repayment form")
		return
	}
	expectedVer, err := parsePositiveVersion(r.FormValue("expected_version"))
	if err != nil {
		redirectWithErr(w, r, dest, err.Error())
		return
	}
	amountMinor, err := strconv.ParseInt(r.FormValue("amount_minor"), 10, 64)
	if err != nil {
		redirectWithErr(w, r, dest, "invalid repayment amount")
		return
	}

	_, _, err = s.store.AddRepayment(
		tripID,
		expectedVer,
		r.FormValue("from"),
		r.FormValue("to"),
		amountMinor,
		r.FormValue("note"),
	)
	if err != nil {
		redirectWithErr(w, r, dest, humanError(err))
		return
	}
	redirectWithFlash(w, r, dest, "Repayment recorded.")
}

func (s *Server) handleLockForm(w http.ResponseWriter, r *http.Request) {
	if !allowSameOriginPost(w, r) {
		return
	}
	tripID := r.PathValue("id")
	dest := tripPath(tripID) + "/settlement"
	if err := r.ParseForm(); err != nil {
		redirectWithErr(w, r, dest, "invalid lock request")
		return
	}
	expectedVer, err := parsePositiveVersion(r.FormValue("expected_version"))
	if err != nil {
		redirectWithErr(w, r, dest, err.Error())
		return
	}
	locked := r.FormValue("locked") == "true"

	if _, err := s.store.SetLocked(tripID, expectedVer, locked); err != nil {
		redirectWithErr(w, r, dest, humanError(err))
		return
	}
	msg := "Trip reopened for new expenses."
	if locked {
		msg = "Trip locked for final settlement."
	}
	redirectWithFlash(w, r, dest, msg)
}

type apiCreateTripReq struct {
	Name         string          `json:"name"`
	BaseCurrency string          `json:"base_currency"`
	Members      []ledger.Member `json:"members"`
}

func (s *Server) handleAPICreateTrip(w http.ResponseWriter, r *http.Request) {
	var req apiCreateTripReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := ledger.ParseCurrency(req.BaseCurrency)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	trip, err := s.store.CreateTrip(req.Name, cur, req.Members)
	if err != nil {
		writeJSONError(w, statusForErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, trip)
}

func (s *Server) handleAPIGetTrip(w http.ResponseWriter, r *http.Request) {
	trip, err := s.store.GetTrip(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, statusForErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, trip)
}

type apiAddExpenseReq struct {
	ExpectedVersion int64               `json:"expected_version"`
	IdempotencyKey  string              `json:"idempotency_key"`
	Description     string              `json:"description"`
	PaidBy          string              `json:"paid_by"`
	Amount          string              `json:"amount"`
	Currency        string              `json:"currency"`
	Mode            ledger.SplitMode    `json:"mode"`
	Shares          []ledger.ShareInput `json:"shares"`
}

func (s *Server) handleAPIAddExpense(w http.ResponseWriter, r *http.Request) {
	var req apiAddExpenseReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := ledger.ParseCurrency(req.Currency)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	amtMinor, err := ledger.ParseMinor(req.Amount, cur)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode := req.Mode
	if mode == "" {
		mode = ledger.SplitEqual
	}

	trip, exp, err := s.store.AddExpense(r.PathValue("id"), req.ExpectedVersion, ledger.AddExpenseInput{
		IdempotencyKey: req.IdempotencyKey,
		Description:    req.Description,
		PaidBy:         req.PaidBy,
		AmountMinor:    amtMinor,
		Currency:       cur,
		Mode:           mode,
		Shares:         req.Shares,
	})
	if err != nil {
		writeJSONError(w, statusForErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"trip_version": trip.Version,
		"expense":      exp,
	})
}

func (s *Server) handleAPIGetSettlement(w http.ResponseWriter, r *http.Request) {
	_, plan, ok := s.loadTripAndPlan(w, r.PathValue("id"), true)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) renderPage(w http.ResponseWriter, tmpl *template.Template, data pageData) {
	// Buffer before writing headers so a template error still returns clean HTTP 500.
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (s *Server) loadTripAndPlan(w http.ResponseWriter, tripID string, asJSON bool) (ledger.Trip, settle.Plan, bool) {
	trip, err := s.store.GetTrip(tripID)
	if err != nil {
		if asJSON {
			writeJSONError(w, statusForErr(err), err.Error())
		} else {
			http.Error(w, humanError(err), statusForErr(err))
		}
		return ledger.Trip{}, settle.Plan{}, false
	}
	plan, err := settle.Compute(trip)
	if err != nil {
		if asJSON {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		} else {
			http.Error(w, "ledger consistency error", http.StatusInternalServerError)
		}
		return ledger.Trip{}, settle.Plan{}, false
	}
	return trip, plan, true
}

// allowSameOriginPost blocks cross-site browser form submissions using the
// standard Fetch Metadata Sec-Fetch-Site header.
func allowSameOriginPost(w http.ResponseWriter, r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" && site != "none" {
		http.Error(w, "cross-site form submission rejected", http.StatusForbidden)
		return false
	}
	return true
}

func parsePositiveVersion(raw string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || v <= 0 {
		return 0, errors.New("missing or invalid trip revision")
	}
	return v, nil
}

func tripPath(tripID string) string {
	return "/trips/" + url.PathEscape(tripID)
}

func statusForErr(err error) int {
	switch {
	case errors.Is(err, store.ErrTripNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrVersionConflict), errors.Is(err, ledger.ErrTripLocked):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func humanError(err error) string {
	switch {
	case errors.Is(err, store.ErrVersionConflict):
		return "Someone else updated this trip while you were editing. Please reload and try again."
	case errors.Is(err, ledger.ErrTripLocked):
		return "This trip is locked for settlement. Reopen it before adding expenses."
	default:
		return strings.TrimPrefix(err.Error(), "ledger: ")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid JSON body: unexpected trailing data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func redirectWithFlash(w http.ResponseWriter, r *http.Request, base, msg string) {
	http.Redirect(w, r, base+"?flash="+url.QueryEscape(msg), http.StatusSeeOther)
}

func redirectWithErr(w http.ResponseWriter, r *http.Request, base, msg string) {
	http.Redirect(w, r, base+"?err="+url.QueryEscape(msg), http.StatusSeeOther)
}
