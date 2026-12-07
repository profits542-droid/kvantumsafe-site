# Internal Volet Payout API

## Защищенный эндпоинт для массовых выплат

**Endpoint:** `POST /api/internal/payout`

**Host:** `https://kvantumsafe.tech` (или локально `http://localhost:8080`)

### Аутентификация

Каждый запрос **ТРЕБУЕТ** заголовок `X-Internal-Secret`, который должен точно совпадать со значением переменной окружения `INTERNAL_API_SECRET`.

Сравнение выполняется с защитой от timing attacks используя `crypto/subtle.ConstantTimeCompare`.

### Request Body (JSON)

```json
{
  "payout_id": "payout-20261207-001",
  "project": "tasks",
  "method": "volet",
  "recipient": "user@example.com",
  "amount": 15.50,
  "currency": "USD"
}
```

### Request Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `payout_id` | string | ✅ | Уникальный идентификатор выплаты (защита от дублирования) |
| `project` | string | ✅ | Целевой проект: `tasks` или `cloud` |
| `method` | string | ✅ | Метод выплаты: `volet` или `usdt` |
| `recipient` | string | ✅ | Email или адрес кошелька получателя |
| `amount` | number | ✅ | Сумма выплаты (должна быть > 0) |
| `currency` | string | ✅ | Валюта (например, `USD`, `EUR`) |

### Response (Success)

**Status:** 200 OK

```json
{
  "status": "sent",
  "transfer_id": "volet-txn-123456789"
}
```

### Response (Duplicate Payout)

Если `payout_id` уже был обработан, возвращается текущий статус:

**Status:** 200 OK

```json
{
  "status": "sent",
  "transfer_id": "volet-txn-123456789"
}
```

### Response (Error)

**Status:** 400 Bad Request / 401 Unauthorized / 502 Bad Gateway

```json
{
  "status": "error",
  "error": "Volet API error: ..."
}
```

### Error Cases

| Status | Message | Reason |
|--------|---------|--------|
| 400 | Missing X-Internal-Secret header | Отсутствует заголовок аутентификации |
| 401 | Unauthorized | Неверный секрет в заголовке |
| 400 | Missing required fields | Отсутствуют обязательные поля |
| 400 | Invalid project | project не равен 'tasks' или 'cloud' |
| 400 | Invalid method | method не равен 'volet' или 'usdt' |
| 400 | Invalid amount or currency | Некорректная сумма или валюта |
| 500 | Server misconfiguration | INTERNAL_API_SECRET не установлена |
| 502 | Volet API error | Ошибка при обращении к Volet Merchant API |

### Database Storage

Каждая выплата сохраняется в таблице `volet_payouts` с полями:
- `payout_id` (UNIQUE) - уникальный идентификатор
- `project` - целевой проект
- `method` - метод выплаты
- `recipient` - получатель
- `amount` - сумма
- `currency` - валюта
- `status` - статус (pending, sent, failed, completed)
- `transfer_id` - ID транзакции в системе Volet
- `created_at` - время создания
- `updated_at` - время последнего обновления

### Volet Merchant API Integration

При `method == "volet"`:

1. Генерируется токен: `SHA256(apiSecret:YYYYMMDD:HH)` в UTC
2. Запрос отправляется на: `https://api.volet.com/v1/merchant/payout`
3. Используются переменные окружения:
   - `VOLET_API_NAME` - имя торговца в Volet
   - `VOLET_API_SECRET` - секретный ключ Volet

При `method == "usdt"` выплата создается с статусом `pending` для дальнейшей обработки.

### Environment Variables Required

```bash
INTERNAL_API_SECRET=your-secure-secret-key
VOLET_API_NAME=your-merchant-name
VOLET_API_SECRET=your-volet-secret
```

### Example cURL Request

```bash
curl -X POST https://kvantumsafe.tech/api/internal/payout \
  -H "Content-Type: application/json" \
  -H "X-Internal-Secret: your-secure-secret-key" \
  -d '{
    "payout_id": "payout-20261207-001",
    "project": "tasks",
    "method": "volet",
    "recipient": "user@example.com",
    "amount": 15.50,
    "currency": "USD"
  }'
```

### Security Features

✅ **Timing Attack Protection**: Secret header сравнивается с `crypto/subtle.ConstantTimeCompare`

✅ **Duplicate Prevention**: Уникальный `payout_id` предотвращает повторные выплаты

✅ **Input Validation**: Все поля валидируются перед обработкой

✅ **Secure Token Generation**: Токен для Volet API генерируется с учетом текущего часа в UTC

✅ **Idempotent**: Повторный запрос с тем же `payout_id` вернет статус существующей выплаты
