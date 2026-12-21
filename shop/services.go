package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"time"

	"github.com/Kshitiz1403/parda/synth"
)

var (
	paymentsURL = env("PAYMENTS_URL", "http://payments-api:8080")
	kycURL      = env("KYC_URL", "http://kyc-api:8080")
	bankURL     = env("BANK_URL", "http://bank-gateway:8080")
)

// payments-api

func pay(w http.ResponseWriter, r *http.Request) {
	var req struct{ Card string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	order := orderID()
	if chance(20) {
		// LEAK: a card number in an error message.
		err := fmt.Errorf("card %s declined: insufficient funds", req.Card)
		slog.ErrorContext(r.Context(), err.Error(), "order_id", order)
		http.Error(w, "declined", http.StatusPaymentRequired)
		return
	}
	slog.InfoContext(r.Context(), "card payment settled", "order_id", order, "amount", 100*rand.IntN(5000))
}

func payByUPI(w http.ResponseWriter, r *http.Request) {
	order := orderID()
	res, err := post(r.Context(), bankURL+"/collect", nil, r.Header)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// LEAK: request headers, with the customer's bearer token and cookie.
		slog.WarnContext(r.Context(), fmt.Sprintf("bank returned %d, request headers: %v", res.StatusCode, r.Header), "order_id", order)
		http.Error(w, "try again", http.StatusBadGateway)
		return
	}
	rrn, _ := io.ReadAll(res.Body)
	// Not a leak. The bank's reference looks like an Aadhaar number, and support
	// needs it to trace a payment.
	slog.InfoContext(r.Context(), fmt.Sprintf("UPI txn %s settled", rrn), "order_id", order)
}

// kyc-api

var logRequestBodies = env("LOG_REQUEST_BODIES", "true") == "true"

func verifyCustomer(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if logRequestBodies {
		// LEAK: a debug log that nobody removed.
		slog.InfoContext(r.Context(), "kyc request", "http.request.body", string(body))
	}
	var req struct {
		Aadhaar string `json:"aadhaar_number"`
		PAN     string `json:"pan"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// LEAK: an Aadhaar number in a URL, which tracing records in the span.
	res, err := get(r.Context(), bankURL+"/identity?aadhaar="+url.QueryEscape(req.Aadhaar))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// LEAK: a PAN in a warning.
		slog.WarnContext(r.Context(), fmt.Sprintf("PAN %s does not match the name on record", req.PAN))
		http.Error(w, "not verified", http.StatusUnprocessableEntity)
		return
	}
	slog.InfoContext(r.Context(), "customer verified")
}

// bank-gateway

func collect(w http.ResponseWriter, r *http.Request) {
	if chance(15) {
		slog.ErrorContext(r.Context(), "bank timed out")
		http.Error(w, "timeout", http.StatusGatewayTimeout)
		return
	}
	rrn := fake().RRN()
	slog.InfoContext(r.Context(), "collect request accepted", "rrn", rrn)
	fmt.Fprint(w, rrn)
}

func identity(w http.ResponseWriter, r *http.Request) {
	if chance(25) {
		// LEAK: an Aadhaar number in a message.
		slog.WarnContext(r.Context(), "no match for aadhaar "+r.URL.Query().Get("aadhaar"))
		http.Error(w, "no match", http.StatusNotFound)
	}
}

// customers sends a steady stream of made-up requests.

func beCustomers(ctx context.Context) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			go beCustomer(ctx)
		}
	}
}

func beCustomer(ctx context.Context) {
	g := fake()
	header := http.Header{
		"Authorization": {"Bearer " + g.Token(32)},
		"Cookie":        {"sid=" + g.Token(24) + "; theme=dark"},
	}
	var res *http.Response
	var err error
	switch rand.IntN(3) {
	case 0:
		res, err = post(ctx, paymentsURL+"/pay", map[string]string{"card": synth.Group(g.Card(), " ")}, header)
	case 1:
		res, err = post(ctx, paymentsURL+"/upi", nil, header)
	case 2:
		res, err = post(ctx, kycURL+"/kyc", map[string]string{
			"aadhaar_number": synth.Group(g.Aadhaar(), " "), "pan": g.PAN(), "otp": g.Digits(6),
		}, header)
	}
	if err == nil {
		res.Body.Close()
	}
}

func post(ctx context.Context, url string, body any, header http.Header) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"Authorization", "Cookie"} {
		req.Header[name] = header[name]
	}
	req.Header.Set("Content-Type", "application/json")
	return client.Do(req)
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

func fake() *synth.Gen { return synth.New(rand.Uint64()) }

func orderID() string { return fmt.Sprintf("ORD-%08d", rand.IntN(1e8)) }

func chance(percent int) bool { return rand.IntN(100) < percent }
