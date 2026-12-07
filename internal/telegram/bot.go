package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

// Config содержит настройки Telegram бота
type Config struct {
	BotToken string
	ChatID   string
}

// LoadConfig загружает конфигурацию из переменных окружения
func LoadConfig() Config {
	return Config{
		BotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		ChatID:   os.Getenv("TELEGRAM_CHAT_ID"),
	}
}

// SendMessage отправляет текстовое сообщение в Telegram
func SendMessage(config Config, text string) error {
	if config.BotToken == "" || config.ChatID == "" {
		log.Printf("telegram: bot credentials not configured")
		return nil // Не падаем, просто пропускаем
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", config.BotToken)
	payload := map[string]interface{}{
		"chat_id":    config.ChatID,
		"text":       text,
		"parse_mode": "HTML",
	}

	return sendTelegramRequest(url, payload)
}

// SendMessageWithButtons отправляет сообщение с inline-кнопками
func SendMessageWithButtons(config Config, text string, buttons [][]InlineButton) (int, error) {
	if config.BotToken == "" || config.ChatID == "" {
		log.Printf("telegram: bot credentials not configured")
		return 0, nil
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", config.BotToken)
	payload := map[string]interface{}{
		"chat_id":      config.ChatID,
		"text":         text,
		"parse_mode":   "HTML",
		"reply_markup": InlineKeyboard{InlineKeyboard: buttons},
	}

	body, err := sendTelegramRequestWithResponse(url, payload)
	if err != nil {
		return 0, err
	}

	// Парсим ответ для получения message_id
	var resp struct {
		Ok     bool `json:"ok"`
		Result struct {
			MessageID int `json:"message_id"`
		} `json:"result"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, fmt.Errorf("failed to parse telegram response: %w", err)
	}

	if !resp.Ok {
		return 0, fmt.Errorf("telegram API returned ok=false")
	}

	return resp.Result.MessageID, nil
}

// EditMessage редактирует существующее сообщение
func EditMessage(config Config, messageID int, text string) error {
	if config.BotToken == "" || config.ChatID == "" {
		log.Printf("telegram: bot credentials not configured")
		return nil
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/editMessageText", config.BotToken)
	payload := map[string]interface{}{
		"chat_id":    config.ChatID,
		"message_id": messageID,
		"text":       text,
		"parse_mode": "HTML",
	}

	return sendTelegramRequest(url, payload)
}

// InlineButton представляет inline-кнопку
type InlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

// InlineKeyboard представляет клавиатуру с inline-кнопками
type InlineKeyboard struct {
	InlineKeyboard [][]InlineButton `json:"inline_keyboard"`
}

// Update представляет обновление от Telegram
type Update struct {
	UpdateID      int            `json:"update_id"`
	CallbackQuery *CallbackQuery `json:"callback_query,omitempty"`
}

// CallbackQuery представляет нажатие на inline-кнопку
type CallbackQuery struct {
	ID      string `json:"id"`
	From    User   `json:"from"`
	Message Message `json:"message"`
	Data    string `json:"data"`
}

// User представляет пользователя Telegram
type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

// Message представляет сообщение Telegram
type Message struct {
	MessageID int    `json:"message_id"`
	Text      string `json:"text"`
}

// GetUpdates получает обновления от Telegram (long polling)
func GetUpdates(config Config, offset int) ([]Update, error) {
	if config.BotToken == "" {
		return nil, fmt.Errorf("telegram bot token not configured")
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates", config.BotToken)
	payload := map[string]interface{}{
		"offset":  offset,
		"timeout": 30,
	}

	body, err := sendTelegramRequestWithResponse(url, payload)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Ok     bool     `json:"ok"`
		Result []Update `json:"result"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse telegram response: %w", err)
	}

	if !resp.Ok {
		return nil, fmt.Errorf("telegram API returned ok=false")
	}

	return resp.Result, nil
}

// AnswerCallbackQuery отвечает на callback query
func AnswerCallbackQuery(config Config, callbackID string, text string) error {
	if config.BotToken == "" {
		return nil
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/answerCallbackQuery", config.BotToken)
	payload := map[string]interface{}{
		"callback_query_id": callbackID,
		"text":              text,
	}

	return sendTelegramRequest(url, payload)
}

// sendTelegramRequest отправляет запрос к Telegram API без ожидания тела ответа
func sendTelegramRequest(url string, payload interface{}) error {
	_, err := sendTelegramRequestWithResponse(url, payload)
	return err
}

// sendTelegramRequestWithResponse отправляет запрос к Telegram API и возвращает тело ответа
func sendTelegramRequestWithResponse(url string, payload interface{}) ([]byte, error) {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 35 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram API error (status %d): %s", resp.StatusCode, string(body))
	}

	return body, nil
}
