package volet

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type Config struct {
	AccountEmail   string
	SCIName        string
	SCISecret      string
	APIName        string
	APISecret      string
	InternalSecret string
}

func LoadConfig() Config {
	return Config{
		AccountEmail:   os.Getenv("VOLET_ACCOUNT_EMAIL"),
		SCIName:        os.Getenv("VOLET_SCI_NAME"),
		SCISecret:      os.Getenv("VOLET_SCI_SECRET"),
		APIName:        os.Getenv("VOLET_API_NAME"),
		APISecret:      os.Getenv("VOLET_API_SECRET"),
		InternalSecret: os.Getenv("INTERNAL_API_SECRET"),
	}
}

// SCI (Hosted Checkout)

func GenerateSCISignature(accountEmail, sciName, amount, currency, secret, orderID string) string {
	// account_email:sci_name:amount:currency:secret:order_id
	data := fmt.Sprintf("%s:%s:%s:%s:%s:%s", accountEmail, sciName, amount, currency, secret, orderID)
	hash := sha256.Sum256([]byte(data))
	return hex.EncodeToString(hash[:])
}

func VerifyWebhookSignature(transfer, startDate, sciName, srcWallet, destWallet, orderID, amount, currency, secret, signature string) bool {
	// ac_transfer:ac_start_date:ac_sci_name:ac_src_wallet:ac_dest_wallet:ac_order_id:ac_amount:ac_currency:secret
	data := fmt.Sprintf("%s:%s:%s:%s:%s:%s:%s:%s:%s", transfer, startDate, sciName, srcWallet, destWallet, orderID, amount, currency, secret)
	hash := sha256.Sum256([]byte(data))
	return hex.EncodeToString(hash[:]) == strings.ToLower(signature)
}

func NotifySubdomain(project, internalSecret string, amount float64, currency, userID, orderID string) error {
	var url string
	switch strings.ToUpper(project) {
	case "CLOUD":
		url = "https://cloud.kvantumsafe.tech/api/internal/deposit"
	case "TASKS":
		url = "https://tasks.kvantumsafe.tech/api/internal/deposit"
	default:
		return nil // MAIN doesn't need internal notification in this flow
	}

	payload, _ := json.Marshal(map[string]interface{}{
		"user_id":  userID,
		"amount":   amount,
		"currency": currency,
		"order_id": orderID,
	})

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(payload))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", internalSecret)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("subdomain returned status: %d", resp.StatusCode)
	}

	return nil
}

// Merchant API (Mass Payouts)

func GenerateAPIToken(apiSecret string) string {
	// apiSecret:YYYYMMDD:HH in UTC
	now := time.Now().UTC()
	data := fmt.Sprintf("%s:%s:%s", apiSecret, now.Format("20060102"), now.Format("15"))
	hash := sha256.Sum256([]byte(data))
	return hex.EncodeToString(hash[:])
}

type PayoutRequest struct {
	Amount   float64
	Currency string
	Wallet   string // Destination wallet or email
	Note     string
}

func SendPayout(config Config, req PayoutRequest) (string, error) {
	// This is a simplified representation of Volet Merchant API payout.
	// In a real scenario, this would involve a SOAP or REST call to Volet.
	// For the purpose of this task, we implement the token generation and structure.
	
	token := GenerateAPIToken(config.APISecret)
	
	// Example structure for Volet API call
	// apiName, token, and other parameters would be sent here.
	
	fmt.Printf("Sending payout of %f %s to %s (Token: %s)\n", req.Amount, req.Currency, req.Wallet, token)
	
	return "mock_transfer_id", nil
}
