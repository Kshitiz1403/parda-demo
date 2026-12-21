// Command shop runs one service of a made-up payments company. The services
// leak personal data into their logs and traces in the ways real ones do: each
// leak is marked LEAK. Every value is fake.
//
// usage: shop payments-api|kyc-api|bank-gateway|customers
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: shop payments-api|kyc-api|bank-gateway|customers")
	}
	name := os.Args[1]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := setupTelemetry(ctx, name)
	if err != nil {
		log.Fatal(err)
	}
	defer shutdown()

	mux := http.NewServeMux()
	switch name {
	case "payments-api":
		mux.HandleFunc("POST /pay", pay)
		mux.HandleFunc("POST /upi", payByUPI)
	case "kyc-api":
		mux.HandleFunc("POST /kyc", verifyCustomer)
	case "bank-gateway":
		mux.HandleFunc("POST /collect", collect)
		mux.HandleFunc("GET /identity", identity)
	case "customers":
		beCustomers(ctx)
		return
	default:
		log.Fatalf("unknown service %q", name)
	}

	server := &http.Server{
		Addr:    env("LISTEN", ":8080"),
		Handler: otelhttp.NewHandler(mux, "", otelhttp.WithSpanNameFormatter(spanName)),
	}
	go func() {
		<-ctx.Done()
		server.Shutdown(context.Background())
	}()
	slog.Info(name + " is listening")
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func spanName(_ string, r *http.Request) string { return r.Method + " " + r.URL.Path }

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
