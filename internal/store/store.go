package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type DomainCheck struct {
	ID        int64
	Domain    string
	CreatedAt time.Time
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetConnMaxLifetime(0)

	store := &Store{db: db}
	if err := store.configure(); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := store.seedIfEmpty(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) configure() error {
	pragmas := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA journal_mode = WAL",
	}
	for _, q := range pragmas {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS domain_checks (
			id INTEGER PRIMARY KEY,
			domain TEXT NOT NULL,
			created_at TEXT NOT NULL
		);
	`)
	if err != nil {
		return err
	}
	return s.migrateContent()
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, username, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)`,
		username, string(hash), time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) SetPassword(ctx context.Context, username, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE username = ?`, string(hash), username)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return s.CreateUser(ctx, username, password)
	}
	return nil
}

func (s *Store) Authenticate(ctx context.Context, username, password string, dummyHash []byte) (int64, error) {
	var id int64
	var hash string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, password_hash FROM users WHERE username = ?`, username,
	).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return 0, errInvalidLogin
	}
	if err != nil {
		return 0, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return 0, errInvalidLogin
	}
	return id, nil
}

var errInvalidLogin = errors.New("invalid login")

func (s *Store) InvalidLogin(err error) bool {
	return errors.Is(err, errInvalidLogin)
}

func (s *Store) CreateSession(ctx context.Context, userID int64, token string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		hashToken(token), userID, expires.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) UsernameBySession(ctx context.Context, token string) (string, error) {
	var username string
	var expiresRaw string
	err := s.db.QueryRowContext(ctx, `
		SELECT users.username, sessions.expires_at
		FROM sessions
		JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = ?`,
		hashToken(token),
	).Scan(&username, &expiresRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if err != nil {
		return "", err
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresRaw)
	if err != nil || !expires.After(time.Now()) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
		return "", sql.ErrNoRows
	}
	return username, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

func (s *Store) AddDomainCheck(ctx context.Context, domain string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO domain_checks (domain, created_at) VALUES (?, ?)`,
		domain, time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) RecentDomainChecks(ctx context.Context, limit int) ([]DomainCheck, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, domain, created_at FROM domain_checks ORDER BY id DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DomainCheck
	for rows.Next() {
		var item DomainCheck
		var raw string
		if err := rows.Scan(&item.ID, &item.Domain, &raw); err != nil {
			return nil, err
		}
		item.CreatedAt, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}


type VoletPayment struct {
	ID              int64
	OrderID         string
	Project         string
	UserID          string
	Amount          float64
	Currency        string
	Status          string
	VoletTransferID string
	CreatedAt       time.Time
	PaidAt          *time.Time
}

func (s *Store) CreateVoletPayment(ctx context.Context, p VoletPayment) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO volet_payments (order_id, project, user_id, amount, currency, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.OrderID, p.Project, p.UserID, p.Amount, p.Currency, p.Status, p.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) GetVoletPayment(ctx context.Context, orderID string) (*VoletPayment, error) {
	var p VoletPayment
	var createdAt, paidAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, order_id, project, user_id, amount, currency, status, COALESCE(volet_transfer_id, ''), created_at, COALESCE(paid_at, '')
		FROM volet_payments WHERE order_id = ?`, orderID,
	).Scan(&p.ID, &p.OrderID, &p.Project, &p.UserID, &p.Amount, &p.Currency, &p.Status, &p.VoletTransferID, &createdAt, &paidAt)
	if err != nil {
		return nil, err
	}
	p.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	if paidAt != "" {
		t, _ := time.Parse(time.RFC3339Nano, paidAt)
		p.PaidAt = &t
	}
	return &p, nil
}

func (s *Store) MarkVoletPaymentPaid(ctx context.Context, orderID, transferID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE volet_payments
		SET status = 'paid', volet_transfer_id = ?, paid_at = ?
		WHERE order_id = ? AND status = 'pending'`,
		transferID, time.Now().UTC().Format(time.RFC3339Nano), orderID,
	)
	return err
}

func (s *Store) IsVoletTransferExists(ctx context.Context, transferID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM volet_payments WHERE volet_transfer_id = ?`, transferID).Scan(&n)
	return n > 0, err
}

// Payout представляет массовую выплату
type Payout struct {
	ID         int64
	PayoutID   string
	Project    string
	Method     string
	Recipient  string
	Amount     float64
	Currency   string
	Status     string    // pending|sent|completed|failed
	TransferID string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (s *Store) CreatePayout(ctx context.Context, p Payout) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO volet_payouts (payout_id, project, method, recipient, amount, currency, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.PayoutID, p.Project, p.Method, p.Recipient, p.Amount, p.Currency, p.Status,
		p.CreatedAt.UTC().Format(time.RFC3339Nano), p.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *Store) GetPayout(ctx context.Context, payoutID string) (*Payout, error) {
	var p Payout
	var createdAt, updatedAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, payout_id, project, method, recipient, amount, currency, status, COALESCE(transfer_id, ''), created_at, updated_at
		FROM volet_payouts WHERE payout_id = ? OR CAST(id AS TEXT) = ?`, payoutID, payoutID,
	).Scan(&p.ID, &p.PayoutID, &p.Project, &p.Method, &p.Recipient, &p.Amount, &p.Currency, &p.Status, &p.TransferID, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	p.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return &p, nil
}

func (s *Store) UpdatePayoutStatus(ctx context.Context, payoutID, status, transferID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE volet_payouts
		SET status = ?, transfer_id = ?, updated_at = ?
		WHERE payout_id = ? OR CAST(id AS TEXT) = ?`,
		status, transferID, time.Now().UTC().Format(time.RFC3339Nano), payoutID, payoutID,
	)
	return err
}

// UpdatePayoutWithMessageID обновляет статус выплаты и сохраняет telegram_message_id
func (s *Store) UpdatePayoutWithMessageID(ctx context.Context, payoutID, status, transferID string, messageID int) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE volet_payouts
		SET status = ?, transfer_id = ?, telegram_message_id = ?, updated_at = ?
		WHERE payout_id = ? OR CAST(id AS TEXT) = ?`,
		status, transferID, messageID, time.Now().UTC().Format(time.RFC3339Nano), payoutID, payoutID,
	)
	return err
}

// GetPendingPayouts возвращает список выплат со статусом pending_approval
func (s *Store) GetPendingPayouts(ctx context.Context) ([]Payout, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, payout_id, project, method, recipient, amount, currency, status, COALESCE(transfer_id, ''), created_at, updated_at
		FROM volet_payouts
		WHERE status = 'pending_approval'
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var payouts []Payout
	for rows.Next() {
		var p Payout
		var createdAt, updatedAt string
		if err := rows.Scan(&p.ID, &p.PayoutID, &p.Project, &p.Method, &p.Recipient, &p.Amount, &p.Currency, &p.Status, &p.TransferID, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		p.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
		payouts = append(payouts, p)
	}
	return payouts, rows.Err()
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// FinancialSummary содержит финансовую сводку
type FinancialSummary struct {
	TotalIncome      float64 // Общий оборот (принято USD)
	TotalPayouts     float64 // Выплачено исполнителям (USD)
	PlatformFee      float64 // Чистая комиссия платформы (USD) - 10%
	ExportRevenue    float64 // Доля экспортной выручки
}

// GetFinancialSummary получает сводку по финансам
func (s *Store) GetFinancialSummary(ctx context.Context) (FinancialSummary, error) {
	var summary FinancialSummary
	
	// Получаем общий доход из платежей со статусом paid
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0)
		FROM volet_payments
		WHERE status = 'paid' AND currency = 'USD'
	`).Scan(&summary.TotalIncome)
	if err != nil {
		return summary, err
	}

	// Получаем всё выплачено со статусом sent или completed
	err = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0)
		FROM volet_payouts
		WHERE (status = 'sent' OR status = 'completed') AND currency = 'USD'
	`).Scan(&summary.TotalPayouts)
	if err != nil {
		return summary, err
	}

	// Комиссия платформы = (доход - выплаты) * 10%
	// Или комиссия = доход * 10%
	summary.PlatformFee = summary.TotalIncome * 0.1
	summary.ExportRevenue = summary.TotalIncome * 0.9 // 90% остаётся

	return summary, nil
}

// ListVoletPayments получает список всех платежей с пагинацией
func (s *Store) ListVoletPayments(ctx context.Context, limit, offset int) ([]VoletPayment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, order_id, project, user_id, amount, currency, status, COALESCE(volet_transfer_id, ''), created_at, COALESCE(paid_at, '')
		FROM volet_payments
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var payments []VoletPayment
	for rows.Next() {
		var p VoletPayment
		var paidAt string
		err := rows.Scan(&p.ID, &p.OrderID, &p.Project, &p.UserID, &p.Amount, &p.Currency, &p.Status, &p.VoletTransferID, &p.CreatedAt, &paidAt)
		if err != nil {
			return nil, err
		}
		if paidAt != "" {
			t, _ := time.Parse(time.RFC3339Nano, paidAt)
			p.PaidAt = &t
		}
		payments = append(payments, p)
	}
	return payments, rows.Err()
}

// CountVoletPayments получает общее количество платежей
func (s *Store) CountVoletPayments(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM volet_payments`).Scan(&count)
	return count, err
}

// ListPayouts получает список всех выплат с пагинацией
func (s *Store) ListPayouts(ctx context.Context, limit, offset int) ([]Payout, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, payout_id, project, method, recipient, amount, currency, status, COALESCE(transfer_id, ''), created_at, updated_at
		FROM volet_payouts
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var payouts []Payout
	for rows.Next() {
		var p Payout
		var createdAt, updatedAt string
		err := rows.Scan(&p.ID, &p.PayoutID, &p.Project, &p.Method, &p.Recipient, &p.Amount, &p.Currency, &p.Status, &p.TransferID, &createdAt, &updatedAt)
		if err != nil {
			return nil, err
		}
		p.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
		payouts = append(payouts, p)
	}
	return payouts, rows.Err()
}

// CountPayouts получает общее количество выплат
func (s *Store) CountPayouts(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM volet_payouts`).Scan(&count)
	return count, err
}
