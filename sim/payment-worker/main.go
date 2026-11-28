package main

import (
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
)

var operations = []string{
	"authorize", "capture", "refund", "void", "tokenize", "verify",
	"settle", "reconcile", "chargeback", "payout", "receipt",
}

func workerHandler() http.Handler {
	var fault atomic.Value
	fault.Store("none")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /fault", func(w http.ResponseWriter, r *http.Request) {
		mode := r.URL.Query().Get("mode")
		if mode != "none" && mode != "database" && !slices.Contains(operations, mode) {
			http.Error(w, "unknown fault mode", http.StatusBadRequest)
			return
		}
		fault.Store(mode)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		mode := fault.Load().(string)
		databaseUp := 1
		if mode == "database" {
			databaseUp = 0
		}
		fmt.Fprintln(w, "# HELP payment_worker_database_up Whether the simulated payment database probe succeeds.")
		fmt.Fprintln(w, "# TYPE payment_worker_database_up gauge")
		fmt.Fprintf(w, "payment_worker_database_up %d\n", databaseUp)
		fmt.Fprintln(w, "# HELP payment_worker_operation_up Whether a simulated payment operation probe succeeds.")
		fmt.Fprintln(w, "# TYPE payment_worker_operation_up gauge")
		for _, operation := range operations {
			up := databaseUp
			if mode == operation {
				up = 0
			}
			fmt.Fprintf(w, "payment_worker_operation_up{operation=%q} %d\n", operation, up)
		}
	})
	return mux
}

func main() {
	server := &http.Server{
		Addr:              ":8081",
		Handler:           workerHandler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}
