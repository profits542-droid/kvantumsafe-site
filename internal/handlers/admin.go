package handlers

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"kvantum-safe-platform/internal/store"
)

var contentKeyPattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func (a *App) Dashboard(w http.ResponseWriter, r *http.Request) {
	username, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login?lang="+requestLang(r), http.StatusSeeOther)
		return
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	blocks, err := a.store.ListContent(ctx)
	if err != nil {
		log.Printf("список контента: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	products, err := a.store.ListProducts(ctx)
	if err != nil {
		log.Printf("список продуктов: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	data := a.baseView(r)
	data.Username = username
	data.Blocks = blocks
	data.Products = products
	data.Saved = r.URL.Query().Get("saved") == "1"
	data.CSRF = issueCSRF(w)
	a.render(w, "dashboard", data)
}

func (a *App) EditContent(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); !ok {
		http.Redirect(w, r, "/admin/login?lang="+requestLang(r), http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || !validCSRF(r) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	key := r.PostFormValue("key")
	lang := r.PostFormValue("lang")
	value := strings.TrimSpace(r.PostFormValue("value"))
	if !contentKeyPattern.MatchString(key) || (lang != "ru" && lang != "en") || value == "" || len(value) > 8000 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()
	if err := a.store.UpdateContent(ctx, key, lang, value); err != nil {
		log.Printf("сохранение блока: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, dashboardPath(r.PostFormValue("ui_lang"), true), http.StatusSeeOther)
}

func (a *App) EditProduct(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); !ok {
		http.Redirect(w, r, "/admin/login?lang="+requestLang(r), http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || !validCSRF(r) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	item := store.Product{
		ID:      id,
		NameRU:  strings.TrimSpace(r.PostFormValue("name_ru")),
		NameEN:  strings.TrimSpace(r.PostFormValue("name_en")),
		DescRU:  strings.TrimSpace(r.PostFormValue("desc_ru")),
		DescEN:  strings.TrimSpace(r.PostFormValue("desc_en")),
		PriceRU: strings.TrimSpace(r.PostFormValue("price_ru")),
		PriceEN: strings.TrimSpace(r.PostFormValue("price_en")),
		Status:  strings.TrimSpace(r.PostFormValue("status")),
	}
	item.Price = item.PriceEN
	if !validProduct(item) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()
	if err := a.store.UpdateProduct(ctx, item); err != nil {
		log.Printf("сохранение продукта: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, dashboardPath(r.PostFormValue("ui_lang"), true), http.StatusSeeOther)
}

func validProduct(item store.Product) bool {
	fields := []string{item.NameRU, item.NameEN, item.DescRU, item.DescEN, item.PriceRU, item.PriceEN, item.Status}
	for _, field := range fields {
		if field == "" || len(field) > 4000 {
			return false
		}
	}
	return len(item.Status) <= 32
}

func dashboardPath(lang string, saved bool) string {
	path := "/admin/dashboard"
	if lang == "en" {
		path += "?lang=en"
	} else {
		path += "?lang=ru"
	}
	if saved {
		path += "&saved=1"
	}
	return path
}

// FinanceRow представляет строку в таблице финансов
type FinanceRow struct {
	Type       string  // "payment" или "payout"
	ID         string  // order_id или payout_id
	Project    string
	Amount     float64
	Currency   string
	Status     string
	CreatedAt  string
	Recipient  string // для выплат
	Method     string // для выплат
}

// FinancePageData содержит данные для страницы финансов
type FinancePageData struct {
	Summary      store.FinancialSummary
	Payments     []store.VoletPayment
	Payouts      []store.Payout
	TotalPayments int
	TotalPayouts int
	Page         int
	PageSize     int
}

// AdminFinance показывает финансовую сводку и таблицы платежей
func (a *App) AdminFinance(w http.ResponseWriter, r *http.Request) {
	username, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login?lang="+requestLang(r), http.StatusSeeOther)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	// Получаем финансовую сводку
	summary, err := a.store.GetFinancialSummary(ctx)
	if err != nil {
		log.Printf("финансовая сводка: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Получаем списки платежей и выплат (с пагинацией)
	page := 1
	if p := r.URL.Query().Get("page"); p != "" {
		if pNum, err := strconv.Atoi(p); err == nil && pNum > 0 {
			page = pNum
		}
	}
	pageSize := 20
	offset := (page - 1) * pageSize

	payments, err := a.store.ListVoletPayments(ctx, pageSize, offset)
	if err != nil {
		log.Printf("список платежей: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	payouts, err := a.store.ListPayouts(ctx, pageSize, offset)
	if err != nil {
		log.Printf("список выплат: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	totalPayments, _ := a.store.CountVoletPayments(ctx)
	totalPayouts, _ := a.store.CountPayouts(ctx)

	data := a.baseView(r)
	data.Username = username
	data.CSRF = issueCSRF(w)

	// Добавляем финансовые данные в шаблон через поле Text
	if data.Text == nil {
		data.Text = make(map[string]string)
	}
	data.Text["total_income"] = fmt.Sprintf("%.2f", summary.TotalIncome)
	data.Text["total_payouts"] = fmt.Sprintf("%.2f", summary.TotalPayouts)
	data.Text["platform_fee"] = fmt.Sprintf("%.2f", summary.PlatformFee)
	data.Text["export_revenue"] = fmt.Sprintf("%.2f", summary.ExportRevenue)
	data.Text["total_payments_count"] = fmt.Sprintf("%d", totalPayments)
	data.Text["total_payouts_count"] = fmt.Sprintf("%d", totalPayouts)
	data.Text["current_page"] = fmt.Sprintf("%d", page)

	// Добавляем платежи и выплаты непосредственно в viewData для шаблона
	data.Payments = payments
	data.Payouts = payouts

	a.render(w, "finance", data)
}

// AdminFinanceExport экспортирует финансовые данные в CSV
func (a *App) AdminFinanceExport(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	// Получаем все платежи и выплаты
	payments, _ := a.store.ListVoletPayments(ctx, 10000, 0)
	payouts, _ := a.store.ListPayouts(ctx, 10000, 0)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"finance-export.csv\"")

	// Пишем BOM для правильной кодировки в Excel
	w.Write([]byte("\xef\xbb\xbf"))

	// Заголовок CSV
	fmt.Fprint(w, "Type,ID,Project,Amount,Currency,Status,Created At,Recipient,Method\n")

	// Платежи
	for _, p := range payments {
		fmt.Fprintf(w, "Payment,%s,%s,%.2f,%s,%s,%s,,\n",
			p.OrderID, p.Project, p.Amount, p.Currency, p.Status, p.CreatedAt)
	}

	// Выплаты
	for _, p := range payouts {
		fmt.Fprintf(w, "Payout,%s,%s,%.2f,%s,%s,%s,%s,%s\n",
			p.PayoutID, p.Project, p.Amount, p.Currency, p.Status,
			p.CreatedAt.Format("2006-01-02 15:04 UTC"), p.Recipient, p.Method)
	}
}
