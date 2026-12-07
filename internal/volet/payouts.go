package volet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Payout представляет запрос на массовую выплату
type Payout struct {
	PayoutID  string  `json:"payout_id"`
	Project   string  `json:"project"` // tasks|cloud
	Method    string  `json:"method"`  // volet|usdt
	Recipient string  `json:"recipient"`
	Amount    float64 `json:"amount"`
	Currency  string  `json:"currency"`
}

// PayoutResponse представляет ответ о выплате
type PayoutResponse struct {
	Status     string `json:"status"` // sent|error
	TransferID string `json:"transfer_id,omitempty"`
	Error      string `json:"error,omitempty"`
}

// SendPayoutViaVoletAPI отправляет выплату через Volet Merchant API
// Возвращает transfer_id если успешно, иначе ошибку
func SendPayoutViaVoletAPI(config Config, payout Payout) (string, error) {
	if config.APIName == "" || config.APISecret == "" {
		return "", fmt.Errorf("volet API credentials not configured")
	}

	// Генерируем токен: SHA256(apiSecret:YYYYMMDD:HH)
	token := GenerateAPIToken(config.APISecret)

	// Формируем payload для Volet Merchant API
	payload := map[string]interface{}{
		"merchant_name":     config.APIName,
		"token":             token,
		"recipient_wallet":  payout.Recipient,
		"amount":            payout.Amount,
		"currency":          payout.Currency,
		"transaction_id":    payout.PayoutID,
		"method":            payout.Method,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal payload: %w", err)
	}

	// Отправляем запрос к Volet API
	// Эндпоинт: https://api.volet.com/v1/merchant/payout
	url := "https://api.volet.com/v1/merchant/payout"
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send payout request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("volet API error (status %d): %s", resp.StatusCode, string(body))
	}

	// Парсим ответ от Volet
	var voletResp struct {
		Status      string `json:"status"`
		TransferID  string `json:"transfer_id"`
		Message     string `json:"message"`
	}

	if err := json.Unmarshal(body, &voletResp); err != nil {
		return "", fmt.Errorf("failed to parse volet response: %w", err)
	}

	if voletResp.Status != "success" && voletResp.TransferID == "" {
		return "", fmt.Errorf("volet API returned unsuccessful status: %s, message: %s", voletResp.Status, voletResp.Message)
	}

	return voletResp.TransferID, nil
}
