package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"kvantum-safe-platform/internal/store"
	"kvantum-safe-platform/internal/volet"
)

func TestInternalPayoutMissingSecret(t *testing.T) {
	oldSecret := os.Getenv("INTERNAL_API_SECRET")
	defer os.Setenv("INTERNAL_API_SECRET", oldSecret)
	os.Setenv("INTERNAL_API_SECRET", "test-secret-key")

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("Failed to open store: %v", err)
	}
	defer st.Close()

	app := &App{store: st}

	body := map[string]interface{}{
		"payout_id": "test-001",
		"project":   "tasks",
		"method":    "volet",
		"recipient": "user@example.com",
		"amount":    15.50,
		"currency":  "USD",
	}

	bodyBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/internal/payout", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	app.InternalPayout(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", w.Code)
	}
}

func TestInternalPayoutInvalidSecret(t *testing.T) {
	oldSecret := os.Getenv("INTERNAL_API_SECRET")
	defer os.Setenv("INTERNAL_API_SECRET", oldSecret)
	os.Setenv("INTERNAL_API_SECRET", "correct-secret")

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("Failed to open store: %v", err)
	}
	defer st.Close()

	app := &App{store: st}

	body := map[string]interface{}{
		"payout_id": "test-002",
		"project":   "tasks",
		"method":    "volet",
		"recipient": "user@example.com",
		"amount":    15.50,
		"currency":  "USD",
	}

	bodyBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/internal/payout", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", "wrong-secret")

	w := httptest.NewRecorder()
	app.InternalPayout(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", w.Code)
	}
}

func TestInternalPayoutMissingFields(t *testing.T) {
	oldSecret := os.Getenv("INTERNAL_API_SECRET")
	defer os.Setenv("INTERNAL_API_SECRET", oldSecret)
	os.Setenv("INTERNAL_API_SECRET", "test-secret-missing")

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("Failed to open store: %v", err)
	}
	defer st.Close()

	app := &App{store: st}

	body := map[string]interface{}{
		"project":  "tasks",
		"method":   "volet",
		"recipient": "user@example.com",
		"amount":   15.50,
		"currency": "USD",
	}

	bodyBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/internal/payout", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", "test-secret-missing")

	w := httptest.NewRecorder()
	app.InternalPayout(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestInternalPayoutInvalidProject(t *testing.T) {
	oldSecret := os.Getenv("INTERNAL_API_SECRET")
	defer os.Setenv("INTERNAL_API_SECRET", oldSecret)
	os.Setenv("INTERNAL_API_SECRET", "test-secret-proj")

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("Failed to open store: %v", err)
	}
	defer st.Close()

	app := &App{store: st}

	body := map[string]interface{}{
		"payout_id": "test-003",
		"project":   "invalid-project",
		"method":    "volet",
		"recipient": "user@example.com",
		"amount":    15.50,
		"currency":  "USD",
	}

	bodyBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/internal/payout", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", "test-secret-proj")

	w := httptest.NewRecorder()
	app.InternalPayout(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestVoletPayoutStructure(t *testing.T) {
	payout := volet.Payout{
		PayoutID:  "test-001",
		Project:   "tasks",
		Method:    "volet",
		Recipient: "user@example.com",
		Amount:    15.50,
		Currency:  "USD",
	}

	data, err := json.Marshal(payout)
	if err != nil {
		t.Fatalf("Failed to marshal payout: %v", err)
	}

	var unmarshaled volet.Payout
	err = json.Unmarshal(data, &unmarshaled)
	if err != nil {
		t.Fatalf("Failed to unmarshal payout: %v", err)
	}

	if unmarshaled.PayoutID != payout.PayoutID {
		t.Errorf("PayoutID mismatch")
	}
}

func TestPayoutResponseStructure(t *testing.T) {
	resp := volet.PayoutResponse{
		Status:     "sent",
		TransferID: "txn-123456",
	}

	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("Failed to marshal response: %v", err)
	}

	var unmarshaled volet.PayoutResponse
	err = json.Unmarshal(data, &unmarshaled)
	if err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if unmarshaled.Status != resp.Status {
		t.Errorf("Status mismatch")
	}
}
