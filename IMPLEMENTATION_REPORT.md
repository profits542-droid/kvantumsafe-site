# KvantumPayouts - Internal Payout API Implementation Report

## ✅ Статус: Завершено

**Дата:** 7 декабря 2026

**Коммиты:**
- `5ae3ca2` - Add internal Volet payout endpoint
- `5ce4a39` - Fix: correct ConstantTimeCompare logic and add comprehensive tests

---

## 📋 Выполненные требования

### 1. ✅ Создание метода и HTTP-обработчика POST /api/internal/payout

**Файл:** `internal/handlers/volet.go` (метод `InternalPayout`)

Реализованы следующие функции:
- Проверка заголовка `X-Internal-Secret` на строгое совпадение
- JSON парсинг запроса с полями: `payout_id`, `project`, `method`, `recipient`, `amount`, `currency`
- Валидация всех обязательных полей
- Защита от повторной выплаты по уникальному `payout_id`
- Интеграция с Volet Merchant API при `method == "volet"`
- Возврат JSON ответа с `status` и `transfer_id`

### 2. ✅ Сохранение заявок в таблицу volet_payouts

**Файл:** `internal/store/database.go`

Создана таблица со следующей структурой:
```sql
CREATE TABLE IF NOT EXISTS volet_payouts (
    id INTEGER PRIMARY KEY,
    payout_id TEXT NOT NULL UNIQUE,
    project TEXT NOT NULL,
    method TEXT NOT NULL,
    recipient TEXT NOT NULL,
    amount REAL NOT NULL,
    currency TEXT NOT NULL,
    status TEXT NOT NULL,
    transfer_id TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
```

### 3. ✅ Отправка через Volet Merchant API

**Файл:** `internal/volet/payouts.go` (функция `SendPayoutViaVoletAPI`)

Реализована отправка выплат:
- Генерация токена: `SHA256(apiSecret:YYYYMMDD:HH)` в UTC
- Формирование payload для Volet API
- POST запрос на `https://api.volet.com/v1/merchant/payout`
- Парсинг ответа с извлечением `transfer_id`
- Обработка ошибок и возврат статусов

### 4. ✅ Регистрация маршрута в main.go

**Файл:** `cmd/web/main.go` (строка 70)

```go
mux.HandleFunc("POST /api/internal/payout", app.InternalPayout)
```

### 5. ✅ Проверка сборки

```bash
go build ./...      # ✓ Успешно
go test ./...       # ✓ Все тесты проходят
```

---

## 🔐 Функции безопасности

### Аутентификация
- ✅ Проверка заголовка `X-Internal-Secret` обязательна
- ✅ Защита от timing attacks: использован `crypto/subtle.ConstantTimeCompare`
- ✅ Возврат 401 при отсутствии или неверном секрете

### Защита от дублирования
- ✅ Уникальное ограничение на `payout_id` в БД
- ✅ Проверка существования выплаты перед созданием
- ✅ Возврат статуса существующей выплаты при дублировании

### Валидация входных данных
- ✅ Проверка всех обязательных полей
- ✅ Валидация `project` (только `tasks` или `cloud`)
- ✅ Валидация `method` (только `volet` или `usdt`)
- ✅ Проверка `amount > 0`
- ✅ Нормализация значений

---

## 🧪 Тестовое покрытие

Написаны следующие тесты в `internal/handlers/payout_test.go`:

1. `TestInternalPayoutMissingSecret` - Проверка отсутствия заголовка ✅
2. `TestInternalPayoutInvalidSecret` - Проверка неверного секрета ✅
3. `TestInternalPayoutMissingFields` - Проверка отсутствия полей ✅
4. `TestInternalPayoutInvalidProject` - Проверка неверного проекта ✅
5. `TestVoletPayoutStructure` - Проверка сериализации ✅
6. `TestPayoutResponseStructure` - Проверка ответа ✅

**Все тесты проходят успешно!**

---

## 📡 API Примеры

### Успешный запрос

```bash
curl -X POST https://kvantumsafe.tech/api/internal/payout \
  -H "Content-Type: application/json" \
  -H "X-Internal-Secret: your-secret" \
  -d '{
    "payout_id": "payout-20261207-001",
    "project": "tasks",
    "method": "volet",
    "recipient": "user@example.com",
    "amount": 15.50,
    "currency": "USD"
  }'
```

### Ответ

```json
{
  "status": "sent",
  "transfer_id": "volet-txn-123456789"
}
```

---

## 📂 Структура изменений

### Новые файлы
- `internal/volet/payouts.go` - Функции отправки выплат
- `internal/handlers/payout_test.go` - Модульные тесты
- `PAYOUT_API.md` - Полная документация API
- `IMPLEMENTATION_REPORT.md` - Этот отчет

### Измененные файлы
- `internal/store/database.go` - Таблица volet_payouts
- `internal/store/store.go` - Методы работы с payouts
- `internal/handlers/volet.go` - Обработчик InternalPayout
- `cmd/web/main.go` - Маршрут POST /api/internal/payout

---

## 🎯 Заключение

Модуль массовых выплат (KvantumPayouts) полностью реализован и готов к использованию поддоменами для инициирования защищенных выплат через Volet Merchant API.

Все требования выполнены ✅
