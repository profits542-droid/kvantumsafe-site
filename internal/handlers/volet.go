package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"kvantum-safe-platform/internal/store"
	"kvantum-safe-platform/internal/telegram"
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

	// Send Telegram notification about successful payment
	go func() {
		tgConfig := telegram.LoadConfig()
		message := fmt.Sprintf("💰 <b>Успешный платеж</b>\n\n"+
			"Проект: <b>%s</b>\n"+
			"User ID: <code>%s</code>\n"+
			"Сумма: <b>%.2f %s</b>\n"+
			"Order ID: <code>%s</code>\n"+
			"Transfer ID: <code>%s</code>",
			strings.ToUpper(payment.Project),
			payment.UserID,
			payment.Amount,
			payment.Currency,
			orderID,
			transfer)
		if err := telegram.SendMessage(tgConfig, message); err != nil {
			log.Printf("telegram notification error: %v", err)
		}
	}()

	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")
}

// InternalPayout обрабатывает POST /api/internal/payout для массовых выплат
// Защищен заголовком X-Internal-Secret
func (a *App) InternalPayout(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Проверяем заголовок X-Internal-Secret на строгое совпадение
	config := volet.LoadConfig()
	secretHeader := r.Header.Get("X-Internal-Secret")

	if secretHeader == "" {
		http.Error(w, "Missing X-Internal-Secret header", http.StatusUnauthorized)
		return
	}

	// Используем subtle.ConstantTimeCompare для защиты от timing attacks
	expectedSecret := config.InternalSecret
	if expectedSecret == "" {
		log.Printf("internal payout: INTERNAL_API_SECRET not configured")
		http.Error(w, "Server misconfiguration", http.StatusInternalServerError)
		return
	}

	// ConstantTimeCompare требует одинаковую длину, поэтому добавляем проверку
	// ConstantTimeCompare возвращает 1 если значения совпадают, 0 если нет
	if len(secretHeader) != len(expectedSecret) || 1 != subtle.ConstantTimeCompare([]byte(secretHeader), []byte(expectedSecret)) {
		log.Printf("internal payout: invalid secret header")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// Парсим JSON запрос
	var req volet.Payout
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Валидируем обязательные поля
	if req.PayoutID == "" || req.Project == "" || req.Method == "" || req.Recipient == "" {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}

	if req.Amount <= 0 || req.Currency == "" {
		http.Error(w, "Invalid amount or currency", http.StatusBadRequest)
		return
	}

	// Нормализуем значения
	project := strings.ToLower(req.Project)
	method := strings.ToLower(req.Method)

	if project != "tasks" && project != "cloud" {
		http.Error(w, "Invalid project: must be 'tasks' or 'cloud'", http.StatusBadRequest)
		return
	}

	if method != "volet" && method != "usdt" {
		http.Error(w, "Invalid method: must be 'volet' or 'usdt'", http.StatusBadRequest)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	// Проверяем, не была ли уже эта выплата обработана (защита от повторной выплаты)
	existing, err := a.store.GetPayout(ctx, req.PayoutID)
	if err == nil && existing != nil {
		// Выплата уже существует, возвращаем её статус
		log.Printf("internal payout: duplicate payout_id %s, status: %s", req.PayoutID, existing.Status)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(volet.PayoutResponse{
			Status:     existing.Status,
			TransferID: existing.TransferID,
		})
		return
	}

	// Сохраняем заявку как pending
	payout := store.Payout{
		PayoutID:  req.PayoutID,
		Project:   project,
		Method:    method,
		Recipient: req.Recipient,
		Amount:    req.Amount,
		Currency:  strings.ToUpper(req.Currency),
		Status:    "pending",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := a.store.CreatePayout(ctx, payout); err != nil {
		log.Printf("internal payout: failed to create payout %s: %v", req.PayoutID, err)
		http.Error(w, "Failed to save payout request", http.StatusInternalServerError)
		return
	}

	// Если метод volet, отправляем через Volet Merchant API
	var transferID string
	var apiErr error

	if method == "volet" {
		transferID, apiErr = volet.SendPayoutViaVoletAPI(config, req)
		if apiErr != nil {
			log.Printf("internal payout: volet API error for %s: %v", req.PayoutID, apiErr)
			// Обновляем статус на failed
			_ = a.store.UpdatePayoutStatus(ctx, req.PayoutID, "failed", "")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(volet.PayoutResponse{
				Status: "error",
				Error:  fmt.Sprintf("Volet API error: %v", apiErr),
			})
			return
		}
		// Обновляем статус на sent
		_ = a.store.UpdatePayoutStatus(ctx, req.PayoutID, "sent", transferID)

		// Send Telegram notification about successful payout
		go func() {
			tgConfig := telegram.LoadConfig()
			message := fmt.Sprintf("💸 <b>Автовыплата выполнена</b>\n\n"+
				"Проект: <b>%s</b>\n"+
				"Метод: <b>%s</b>\n"+
				"Получатель: <code>%s</code>\n"+
				"Сумма: <b>%.2f %s</b>\n"+
				"Payout ID: <code>%s</code>\n"+
				"Transfer ID: <code>%s</code>",
				strings.ToUpper(req.Project),
				strings.ToUpper(req.Method),
				req.Recipient,
				req.Amount,
				req.Currency,
				req.PayoutID,
				transferID)
			if err := telegram.SendMessage(tgConfig, message); err != nil {
				log.Printf("telegram notification error: %v", err)
			}
		}()
	} else {
		// USDT - отправляем как pending, так как это требует отдельной обработки
		transferID = fmt.Sprintf("usdt-%s-%d", req.PayoutID, time.Now().Unix())
		_ = a.store.UpdatePayoutStatus(ctx, req.PayoutID, "pending", transferID)
	}

	// Возвращаем успешный ответ
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(volet.PayoutResponse{
		Status:     "sent",
		TransferID: transferID,
	})
}

// HandleInternalPayoutPending обрабатывает POST /api/internal/payout-pending
// Принимает заявку на выплату, сохраняет со статусом pending_approval и отправляет в Telegram с кнопками
func (a *App) HandleInternalPayoutPending(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Проверяем заголовок X-Internal-Secret
	config := volet.LoadConfig()
	secretHeader := r.Header.Get("X-Internal-Secret")

	if secretHeader == "" {
		http.Error(w, "Missing X-Internal-Secret header", http.StatusUnauthorized)
		return
	}

	expectedSecret := config.InternalSecret
	if expectedSecret == "" {
		log.Printf("payout-pending: INTERNAL_API_SECRET not configured")
		http.Error(w, "Server misconfiguration", http.StatusInternalServerError)
		return
	}

	if len(secretHeader) != len(expectedSecret) || 1 != subtle.ConstantTimeCompare([]byte(secretHeader), []byte(expectedSecret)) {
		log.Printf("payout-pending: invalid secret header")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// Парсим JSON запрос
	var req volet.Payout
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Валидируем обязательные поля
	if req.PayoutID == "" || req.Project == "" || req.Method == "" || req.Recipient == "" {
		http.Error(w, "Missing required fields", http.StatusBadRequest)
		return
	}

	if req.Amount <= 0 || req.Currency == "" {
		http.Error(w, "Invalid amount or currency", http.StatusBadRequest)
		return
	}

	// Нормализуем значения
	project := strings.ToLower(req.Project)
	method := strings.ToLower(req.Method)

	if project != "tasks" && project != "cloud" {
		http.Error(w, "Invalid project: must be 'tasks' or 'cloud'", http.StatusBadRequest)
		return
	}

	if method != "volet" && method != "usdt" {
		http.Error(w, "Invalid method: must be 'volet' or 'usdt'", http.StatusBadRequest)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	// Проверяем, не была ли уже эта выплата обработана
	existing, err := a.store.GetPayout(ctx, req.PayoutID)
	if err == nil && existing != nil {
		log.Printf("payout-pending: duplicate payout_id %s, status: %s", req.PayoutID, existing.Status)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(volet.PayoutResponse{
			Status:     existing.Status,
			TransferID: existing.TransferID,
		})
		return
	}

	// Сохраняем заявку со статусом pending_approval
	payout := store.Payout{
		PayoutID:  req.PayoutID,
		Project:   project,
		Method:    method,
		Recipient: req.Recipient,
		Amount:    req.Amount,
		Currency:  strings.ToUpper(req.Currency),
		Status:    "pending_approval",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := a.store.CreatePayout(ctx, payout); err != nil {
		log.Printf("payout-pending: failed to create payout %s: %v", req.PayoutID, err)
		http.Error(w, "Failed to save payout request", http.StatusInternalServerError)
		return
	}

	// Отправляем сообщение в Telegram с inline-кнопками
	go func() {
		tgConfig := telegram.LoadConfig()
		message := fmt.Sprintf("⏳ <b>Новая заявка на выплату</b>\n\n"+
			"Проект: <b>%s</b>\n"+
			"Метод: <b>%s</b>\n"+
			"Получатель: <code>%s</code>\n"+
			"Сумма: <b>%.2f %s</b>\n"+
			"Payout ID: <code>%s</code>\n\n"+
			"Выберите действие:",
			strings.ToUpper(payout.Project),
			strings.ToUpper(payout.Method),
			payout.Recipient,
			payout.Amount,
			payout.Currency,
			payout.PayoutID)

		buttons := [][]telegram.InlineButton{
			{
				{Text: "✅ Одобрить", CallbackData: fmt.Sprintf("approve_payout:%s", payout.PayoutID)},
				{Text: "❌ Отклонить", CallbackData: fmt.Sprintf("reject_payout:%s", payout.PayoutID)},
			},
		}

		if _, err := telegram.SendMessageWithButtons(tgConfig, message, buttons); err != nil {
			log.Printf("telegram notification error: %v", err)
		}
	}()

	// Возвращаем успешный ответ
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(volet.PayoutResponse{
		Status: "pending_approval",
	})
}

// HandleTelegramWebhook обрабатывает webhook от Telegram
// Принимает Update с CallbackQuery для approve_payout: и reject_payout:
func (a *App) HandleTelegramWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Проверяем заголовок X-Telegram-Bot-Api-Secret-Token, если секрет задан
	if os.Getenv("TELEGRAM_SECRET_TOKEN") != "" {
		if r.Header.Get("X-Telegram-Bot-Api-Secret-Token") != os.Getenv("TELEGRAM_SECRET_TOKEN") {
			log.Printf("telegram webhook: invalid secret token")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)

	var update telegram.Update
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		log.Printf("telegram webhook: failed to decode update: %v", err)
		w.WriteHeader(http.StatusOK)
		return
	}

	// Логируем получение Update
	log.Printf("telegram webhook: received update_id=%d, has_callback_query=%v", update.UpdateID, update.CallbackQuery != nil)

	// Быстро отвечаем Telegram OK (200)
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")

	// Обрабатываем callback query в отдельной горутине
	if update.CallbackQuery != nil {
		go a.handleTelegramCallback(update.CallbackQuery)
	}
}

// handleTelegramCallback обрабатывает нажатие на inline-кнопку в Telegram
func (a *App) handleTelegramCallback(cq *telegram.CallbackQuery) {
	tgConfig := telegram.LoadConfig()
	defer func() {
		// Отвечаем на callback query (убираем "часики" на кнопке)
		_ = telegram.AnswerCallbackQuery(tgConfig, cq.ID, "")
	}()

	// Парсим callback_data: approve_payout:PAYOUT_ID или reject_payout:PAYOUT_ID
	parts := strings.Split(cq.Data, ":")
	if len(parts) != 2 {
		log.Printf("telegram callback: invalid data format: %s", cq.Data)
		return
	}

	action := parts[0]
	payoutID := parts[1]

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Получаем информацию о выплате
	payout, err := a.store.GetPayout(ctx, payoutID)
	if err != nil {
		log.Printf("telegram callback: payout not found: %s, error: %v", payoutID, err)
		_ = telegram.AnswerCallbackQuery(tgConfig, cq.ID, "❌ Выплата не найдена")
		return
	}

	if action == "approve_payout" {
		// Одобряем выплату
		config := volet.LoadConfig()
		payoutReq := volet.Payout{
			PayoutID:  payout.PayoutID,
			Project:   payout.Project,
			Method:    payout.Method,
			Recipient: payout.Recipient,
			Amount:    payout.Amount,
			Currency:  payout.Currency,
		}

		transferID, apiErr := volet.SendPayoutViaVoletAPI(config, payoutReq)
		if apiErr != nil {
			log.Printf("telegram callback approve: volet API error for %s: %v", payoutID, apiErr)
			_ = a.store.UpdatePayoutStatus(ctx, payoutID, "failed", "")
			editText := fmt.Sprintf("❌ <b>Ошибка выплаты</b>\\n\\n"+
				"Payout ID: <code>%s</code>\\n"+
				"Ошибка: %v\\n\\n"+
				"<i>Не удалось отправить через Volet API</i>",
				payoutID, apiErr)
			_ = telegram.EditMessage(tgConfig, cq.Message.MessageID, editText)
			return
		}

		// Обновляем статус на sent
		_ = a.store.UpdatePayoutStatus(ctx, payoutID, "sent", transferID)

		editText := fmt.Sprintf("✅ <b>Выплата одобрена и отправлена</b>\\n\\n"+
			"Проект: <b>%s</b>\\n"+
			"Сумма: <b>%.2f %s</b>\\n"+
			"Получатель: <code>%s</code>\\n"+
			"Transfer ID: <code>%s</code>",
			strings.ToUpper(payout.Project),
			payout.Amount,
			payout.Currency,
			payout.Recipient,
			transferID)
		_ = telegram.EditMessage(tgConfig, cq.Message.MessageID, editText)
		_ = telegram.AnswerCallbackQuery(tgConfig, cq.ID, "✅ Выплата одобрена и отправлена")

	} else if action == "reject_payout" {
		// Отклоняем выплату
		_ = a.store.UpdatePayoutStatus(ctx, payoutID, "rejected", "")

		editText := fmt.Sprintf("❌ <b>Выплата отклонена</b>\\n\\n"+
			"Проект: <b>%s</b>\\n"+
			"Сумма: <b>%.2f %s</b>\\n"+
			"Получатель: <code>%s</code>\\n\\n"+
			"<i>Payout ID: %s</i>",
			strings.ToUpper(payout.Project),
			payout.Amount,
			payout.Currency,
			payout.Recipient,
			payoutID)
		_ = telegram.EditMessage(tgConfig, cq.Message.MessageID, editText)
		_ = telegram.AnswerCallbackQuery(tgConfig, cq.ID, "❌ Выплата отклонена")
	}
}
