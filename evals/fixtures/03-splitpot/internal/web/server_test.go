package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"example.com/splitpot/internal/ledger"
	"example.com/splitpot/internal/settle"
	"example.com/splitpot/internal/store"
)

func newTestServer(t *testing.T) (*Server, ledger.Trip) {
	t.Helper()
	fixedNow := func() time.Time { return time.Date(2026, 7, 1, 14, 0, 0, 0, time.UTC) }
	st := store.NewMemoryStore(ledger.DefaultFXTable(), fixedNow)
	trip, err := st.CreateTrip("Lisbon Weekend", ledger.CurrencyEUR, []ledger.Member{
		{ID: "ana", Name: "Ana"},
		{ID: "ben", Name: "Ben"},
		{ID: "claire", Name: "Claire"},
	})
	if err != nil {
		t.Fatalf("CreateTrip: %v", err)
	}
	srv, err := NewServer(st)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv, trip
}

func TestHTMLTripExpenseAndSettlementFlow(t *testing.T) {
	srv, trip := newTestServer(t)

	// GET / redirects to first trip.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/trips/"+trip.ID {
		t.Fatalf("GET / = %d loc=%q, want 303 to trip", rec.Code, rec.Header().Get("Location"))
	}

	// Submit expense via HTML form (Post/Redirect/Get).
	form := url.Values{
		"expected_version": {"1"},
		"idempotency_key":  {"tok-1"},
		"description":      {"Pastel de nata & coffee"},
		"amount":           {"30.00"},
		"currency":         {"EUR"},
		"paid_by":          {"ana"},
		"participants":     {"ana", "ben", "claire"},
	}
	req := httptest.NewRequest(http.MethodPost, "/trips/"+trip.ID+"/expenses", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "flash=Expense+added") {
		t.Fatalf("POST expense = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Render settlement page and verify simplified transfers appear.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/trips/"+trip.ID+"/settlement", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settlement = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Ben") || !strings.Contains(body, "€10.00") {
		t.Fatalf("settlement HTML missing expected transfer: %s", body)
	}
	// Static CSS is served cleanly via FileServerFS.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "color-scheme: light;") {
		t.Fatalf("GET /static/app.css = %d", rec.Code)
	}

	// Cross-site form POST is rejected with 403 Forbidden.
	csrfReq := httptest.NewRequest(http.MethodPost, "/trips/"+trip.ID+"/expenses", strings.NewReader(form.Encode()))
	csrfReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	csrfReq.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, csrfReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST = %d, want 403", rec.Code)
	}

	// Missing/invalid expected_version redirects with error instead of bypassing locking.
	badForm := url.Values{
		"expected_version": {"invalid"},
		"description":      {"Coffee"},
		"amount":           {"5.00"},
		"currency":         {"EUR"},
		"paid_by":          {"ana"},
		"participants":     {"ana"},
	}
	badReq := httptest.NewRequest(http.MethodPost, "/trips/"+trip.ID+"/expenses", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badReq)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "err=missing+or+invalid+trip+revision") {
		t.Fatalf("invalid expected_version = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestJSONAPIAndConflictHandling(t *testing.T) {
	srv, trip := newTestServer(t)

	payload := map[string]any{
		"expected_version": 1,
		"idempotency_key":  "api-1",
		"description":      "Museum tickets",
		"paid_by":          "ben",
		"amount":           "60.00",
		"currency":         "EUR",
		"mode":             "equal",
		"shares": []map[string]string{
			{"member_id": "ana"},
			{"member_id": "ben"},
			{"member_id": "claire"},
		},
	}
	raw, _ := json.Marshal(payload)

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/trips/"+trip.ID+"/expenses", bytes.NewReader(raw)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api expense = %d body=%s, want 201", rec.Code, rec.Body.String())
	}

	// Stale expected_version with a new idempotency key returns 409 Conflict.
	payload["idempotency_key"] = "api-2"
	raw2, _ := json.Marshal(payload)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/trips/"+trip.ID+"/expenses", bytes.NewReader(raw2)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale POST /api expense = %d, want 409", rec.Code)
	}

	// GET settlement JSON returns exact transfer plan.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/trips/"+trip.ID+"/settlement", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api settlement = %d, want 200", rec.Code)
	}
	var plan settle.Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatalf("unmarshal plan: %v", err)
	}
	if plan.TotalSpent != 6000 || len(plan.Transfers) != 2 {
		t.Fatalf("unexpected settlement plan: %+v", plan)
	}
}
