// Command splitpot runs the SplitPot group expense and trip settlement web app.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"example.com/splitpot/internal/ledger"
	"example.com/splitpot/internal/store"
	"example.com/splitpot/internal/web"
)

func main() {
	st := store.NewMemoryStore(ledger.DefaultFXTable(), time.Now)
	if err := seedDemoTrip(st); err != nil {
		log.Fatalf("seed demo trip: %v", err)
	}

	handler, err := web.NewServer(st)
	if err != nil {
		log.Fatalf("init web server: %v", err)
	}

	addr := os.Getenv("SPLITPOT_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		displayURL := "http://" + addr
		if strings.HasPrefix(addr, ":") {
			displayURL = "http://localhost" + addr
		}
		log.Printf("SplitPot listening on %s", displayURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}

func seedDemoTrip(st *store.MemoryStore) error {
	trip, err := st.CreateTrip("Lisbon Weekend", ledger.CurrencyEUR, []ledger.Member{
		{ID: "ana", Name: "Ana"},
		{ID: "ben", Name: "Ben"},
		{ID: "claire", Name: "Claire"},
	})
	if err != nil {
		return err
	}

	all := []ledger.ShareInput{{MemberID: "ana"}, {MemberID: "ben"}, {MemberID: "claire"}}
	trip, _, err = st.AddExpense(trip.ID, trip.Version, ledger.AddExpenseInput{
		IdempotencyKey: "seed-hotel",
		Description:    "Alfama apartment (2 nights)",
		PaidBy:         "ana",
		AmountMinor:    34000,
		Currency:       ledger.CurrencyEUR,
		Mode:           ledger.SplitEqual,
		Shares:         all,
	})
	if err != nil {
		return err
	}

	_, _, err = st.AddExpense(trip.ID, trip.Version, ledger.AddExpenseInput{
		IdempotencyKey: "seed-dinner",
		Description:    "Seafood dinner in Bairro Alto",
		PaidBy:         "ben",
		AmountMinor:    10000,
		Currency:       ledger.CurrencyUSD,
		Mode:           ledger.SplitEqual,
		Shares:         all,
	})
	return err
}
