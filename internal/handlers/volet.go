package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"kvantum-safe-platform/internal/store"
	"kvantum-safe-platform/internal/volet"
)

func (a *App) VoletCreatePayment(w http.ResponseWriter, r *http.Request) {
	// CORS headers for *.kvantumsafe.tech
	origin := r.Header.Get("Origin")
	if origin != "" && (strings.HasSuffix(origin, ".kvantumsafe.tech") || origin == "https://kvantumsafe.tech") {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	}

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Project string  `json:"project"`
		UserID  string  `json:"user_id"`
		Amount  float64 `json:"amount"`
		Comment string  `json:"comment"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	config := volet.LoadConfig()
	orderID := fmt.Sprintf("%s-%d", strings.ToUpper(req.Project), time.Now().UnixNano())
	currency := "USD" // Default currency

	signature := volet.GenerateSCISignature(
		config.AccountEmail,
		config.SCIName,
		fmt.Sprintf("%.2f", req.Amount),
		currency,
		config.SCISecret,
		orderID,
	)

	// Save to DB
	ctx, cancel := requestContext(r)
	defer cancel()

	err := a.store.CreateVoletPayment(ctx, store.VoletPayment{
		OrderID:   orderID,
		Project:   req.Project,
		UserID:    req.UserID,
		Amount:    req.Amount,
		Currency:  currency,
		Status:    "pending",
		CreatedAt: time.Now(),
	})
	if err != nil {
		log.Printf("volet create payment db error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Success and Fail URLs based on project
	var baseURL string
	switch strings.ToUpper(req.Project) {
	case "CLOUD":
		baseURL = "https://cloud.kvantumsafe.tech"
	case "TASKS":
		baseURL = "https://tasks.kvantumsafe.tech"
	default:
		baseURL = "https://kvantumsafe.tech"
	}

	resp := map[string]string{
		"action":         "https://account.volet.com/sci/",
		"ac_account_email": config.AccountEmail,
		"ac_sci_name":     config.SCIName,
		"ac_amount":       fmt.Sprintf("%.2f", req.Amount),
		"ac_currency":     currency,
		"ac_order_id":     orderID,
		"ac_sign":         signature,
		"ac_comments":     req.Comment,
		"ac_success_url":  baseURL + "/payment/success",
		"ac_success_method": "GET",
		"ac_fail_url":     baseURL + "/payment/fail",
		"ac_fail_method":    "GET",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (a *App) VoletWebhook(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form data", http.StatusBadRequest)
		return
	}

	config := volet.LoadConfig()

	// Verify signature
	transfer := r.FormValue("ac_transfer")
	startDate := r.FormValue("ac_start_date")
	sciName := r.FormValue("ac_sci_name")
	srcWallet := r.FormValue("ac_src_wallet")
	destWallet := r.FormValue("ac_dest_wallet")
	orderID := r.FormValue("ac_order_id")
	amount := r.FormValue("ac_amount")
	currency := r.FormValue("ac_currency")
	signature := r.FormValue("ac_sign")

	if !volet.VerifyWebhookSignature(transfer, startDate, sciName, srcWallet, destWallet, orderID, amount, currency, config.SCISecret, signature) {
		log.Printf("volet webhook signature mismatch for order %s", orderID)
		http.Error(w, "Invalid signature", http.StatusForbidden)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	// Check for duplicate transfer
	exists, err := a.store.IsVoletTransferExists(ctx, transfer)
	if err != nil {
		log.Printf("volet webhook db error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	if exists {
		w.WriteHeader(http.StatusOK)
		return
	}

	// Get payment info
	payment, err := a.store.GetVoletPayment(ctx, orderID)
	if err != nil {
		log.Printf("volet webhook payment not found: %s", orderID)
		http.Error(w, "Payment not found", http.StatusNotFound)
		return
	}

	if payment.Status == "paid" {
		w.WriteHeader(http.StatusOK)
		return
	}

	// Mark as paid
	if err := a.store.MarkVoletPaymentPaid(ctx, orderID, transfer); err != nil {
		log.Printf("volet webhook update db error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Notify subdomains if needed
	go func() {
		err := volet.NotifySubdomain(payment.Project, config.InternalSecret, payment.Amount, payment.Currency, payment.UserID, orderID)
		if err != nil {
			log.Printf("volet subdomain notification error (%s): %v", payment.Project, err)
		}
	}()

	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")
}
