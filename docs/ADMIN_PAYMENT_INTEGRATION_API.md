# ADMIN_PAYMENT_INTEGRATION_API

> 单文件中英双语文档 / Single-file bilingual documentation (Chinese + English)

---

## 中文

### 目标
本文档用于对接外部支付系统（如 `sub2apipay`）与 Sub2API 的 Admin API，覆盖：
- 支付成功后充值
- 用户查询
- 人工余额修正
- 前端购买页参数透传

### 基础地址
- 生产：`https://<your-domain>`
- Beta：`http://<your-server-ip>:8084`

### 认证
推荐使用：
- `x-api-key: admin-<64hex>`
- `Content-Type: application/json`
- 幂等接口额外传：`Idempotency-Key`

说明：管理员 JWT 也可访问 admin 路由，但服务间调用建议使用 Admin API Key。

使用 `x-api-key: adm_sc_…` 时，创建并兑换需授予全站 `redeem.fulfill`。按 ID 或标识查询用户需另授 `users.read`，手动调整余额需另授 `users.balance.write`。

### 1) 一步完成创建并兑换
`POST /api/v1/admin/redeem-codes/create-and-redeem`

用途：在一次请求内创建兑换码并兑换给指定用户。兑换标记与权益发放在同一事务内，若上次只完成了创建，重试可继续兑换。

请求头：
- `x-api-key`
- `Idempotency-Key`

请求体示例：
```json
{
  "code": "s2p_cm1234567890",
  "type": "balance",
  "value": 100.0,
  "user_id": 123,
  "notes": "sub2apipay order: cm1234567890"
}
```

幂等语义：
- 同 `code` 已兑换给同一用户时可重放 `200`。受限密钥还需匹配兑换类型及配置（余额、并发的 `value`，或订阅的 `group_id` 和 `validity_days`）。
- 同 `code` 已兑换给其他用户，或受限密钥请求的配置与已有兑换码冲突，返回 `409 REDEEM_CODE_CONFLICT`。
- 强制幂等键时，缺少 `Idempotency-Key` 返回 `400 IDEMPOTENCY_KEY_REQUIRED`。
- 同一 `Idempotency-Key` 命中响应缓存时，返回 `X-Idempotency-Replayed: true`，缓存脱敏可能将响应中的兑换码显示为 `***`。

请求必填 `code` 和正整数 `user_id`。省略 `type` 时默认为 `balance`，与 `concurrency` 一样要求非零 `value`。使用 `subscription` 时须传 `group_id` 和非零 `validity_days`，`value` 可省略或为 `0`。可选填 `notes`，以及未来的 RFC 3339 `expires_at` 或 1–3650 的 `expires_in_days`，两个过期字段互斥。兑换码使用全站共享的 `code`，新建时使用 3–32 字符的唯一值并在重试中保持一致。

成功响应的 `data.redeem_code` 包含兑换码和兑换结果。受限密钥响应包含 `id`、`code`、`type`、`value`、`status`、`used_by`、`used_at`、`created_at`、`group_id`、`validity_days` 和可选的 `expires_at`。

curl 示例：
```bash
curl -X POST "${BASE}/api/v1/admin/redeem-codes/create-and-redeem" \
  -H "x-api-key: ${KEY}" \
  -H "Idempotency-Key: pay-cm1234567890-success" \
  -H "Content-Type: application/json" \
  -d '{
    "code":"s2p_cm1234567890",
    "type":"balance",
    "value":100.00,
    "user_id":123,
    "notes":"sub2apipay order: cm1234567890"
  }'
```

### 2) 查询用户（可选前置校验）
`GET /api/v1/admin/users/:id`

也可使用 `GET /api/v1/admin/users/lookup`，只传一个 `id`、`email`、`username` 或 `identifier`。返回单个用户对象，受限密钥适用现有用户资料字段白名单。

```bash
curl -s "${BASE}/api/v1/admin/users/123" \
  -H "x-api-key: ${KEY}"
```

### 3) 余额调整（已有接口）
`POST /api/v1/admin/users/:id/balance`

用途：人工补偿 / 扣减，支持 `set` / `add` / `subtract`。

请求体示例（扣减）：
```json
{
  "balance": 100.0,
  "operation": "subtract",
  "notes": "manual correction"
}
```

```bash
curl -X POST "${BASE}/api/v1/admin/users/123/balance" \
  -H "x-api-key: ${KEY}" \
  -H "Idempotency-Key: balance-subtract-cm1234567890" \
  -H "Content-Type: application/json" \
  -d '{
    "balance":100.00,
    "operation":"subtract",
    "notes":"manual correction"
  }'
```

### 4) 购买页 / 自定义页面 URL Query 透传（iframe / 新窗口一致）
当 Sub2API 打开 `purchase_subscription_url` 或用户侧自定义页面 iframe URL 时，会统一追加：
- `user_id`
- `token`
- `theme`（`light` / `dark`）
- `lang`（例如 `zh` / `en`，用于向嵌入页传递当前界面语言）
- `ui_mode`（固定 `embedded`）

示例：
```text
https://pay.example.com/pay?user_id=123&token=<jwt>&theme=light&lang=zh&ui_mode=embedded
```

### 5) 失败处理建议
- 支付成功与充值成功分状态落库
- 回调验签成功后立即标记“支付成功”
- 支付成功但充值失败的订单允许后续重试
- 重试保持相同 `code`，并使用新的 `Idempotency-Key`

### 6) `doc_url` 配置建议
- 查看链接：`https://github.com/Wei-Shaw/sub2api/blob/main/docs/ADMIN_PAYMENT_INTEGRATION_API.md`
- 下载链接：`https://raw.githubusercontent.com/Wei-Shaw/sub2api/main/docs/ADMIN_PAYMENT_INTEGRATION_API.md`

---

## English

### Purpose
This document describes the minimal Sub2API Admin API surface for external payment integrations (for example, `sub2apipay`), including:
- Recharge after payment success
- User lookup
- Manual balance correction
- Purchase page query parameter forwarding

### Base URL
- Production: `https://<your-domain>`
- Beta: `http://<your-server-ip>:8084`

### Authentication
Recommended headers:
- `x-api-key: admin-<64hex>`
- `Content-Type: application/json`
- `Idempotency-Key` for idempotent endpoints

Note: Admin JWT can also access admin routes, but Admin API Key is recommended for server-to-server integration.

With `x-api-key: adm_sc_…`, grant the global `redeem.fulfill` permission for create-and-redeem. User lookup requires `users.read`, and manual balance adjustment requires `users.balance.write`.

### 1) Create and Redeem in one step
`POST /api/v1/admin/redeem-codes/create-and-redeem`

Use this endpoint to create a redeem code and redeem it for a target user in one request. Marking the code used and applying the entitlement share a transaction. A retry can resume redemption after an earlier request only created the code.

Headers:
- `x-api-key`
- `Idempotency-Key`

Request body:
```json
{
  "code": "s2p_cm1234567890",
  "type": "balance",
  "value": 100.0,
  "user_id": 123,
  "notes": "sub2apipay order: cm1234567890"
}
```

Idempotency behavior:
- A code already redeemed for the same user can replay with `200`. Scoped keys must also match the stored type and terms (`value` for balance or concurrency, or `group_id` and `validity_days` for subscriptions).
- A code redeemed for another user, or a scoped request whose terms conflict with the stored code, returns `409 REDEEM_CODE_CONFLICT`.
- When idempotency keys are enforced, a missing `Idempotency-Key` returns `400 IDEMPOTENCY_KEY_REQUIRED`.
- A cached response for the same `Idempotency-Key` returns `X-Idempotency-Replayed: true`. Cache redaction may display the redeem code as `***`.

Send `code` and a positive integer `user_id`. Omitting `type` defaults to `balance`. Balance and concurrency require a nonzero `value`. For `subscription`, send `group_id` and nonzero `validity_days`. The `value` may be omitted or set to `0`. You may also send `notes` and either a future RFC 3339 `expires_at` or an `expires_in_days` of 1–3650. Codes share a site-wide namespace. Use a unique 3–32-character `code` for each operation and reuse it on retries.

On success, `data.redeem_code` contains the code and fulfillment result. For scoped keys it contains `id`, `code`, `type`, `value`, `status`, `used_by`, `used_at`, `created_at`, `group_id`, `validity_days`, and optional `expires_at`.

curl example:
```bash
curl -X POST "${BASE}/api/v1/admin/redeem-codes/create-and-redeem" \
  -H "x-api-key: ${KEY}" \
  -H "Idempotency-Key: pay-cm1234567890-success" \
  -H "Content-Type: application/json" \
  -d '{
    "code":"s2p_cm1234567890",
    "type":"balance",
    "value":100.00,
    "user_id":123,
    "notes":"sub2apipay order: cm1234567890"
  }'
```

### 2) Query User (optional pre-check)
`GET /api/v1/admin/users/:id`

`GET /api/v1/admin/users/lookup` also accepts exactly one of `id`, `email`, `username`, or `identifier`. It returns a single user object with the existing field allowlist for scoped keys.

```bash
curl -s "${BASE}/api/v1/admin/users/123" \
  -H "x-api-key: ${KEY}"
```

### 3) Balance Adjustment (existing API)
`POST /api/v1/admin/users/:id/balance`

Use case: manual correction with `set` / `add` / `subtract`.

Request body example (`subtract`):
```json
{
  "balance": 100.0,
  "operation": "subtract",
  "notes": "manual correction"
}
```

```bash
curl -X POST "${BASE}/api/v1/admin/users/123/balance" \
  -H "x-api-key: ${KEY}" \
  -H "Idempotency-Key: balance-subtract-cm1234567890" \
  -H "Content-Type: application/json" \
  -d '{
    "balance":100.00,
    "operation":"subtract",
    "notes":"manual correction"
  }'
```

### 4) Purchase / Custom Page URL query forwarding (iframe and new tab)
When Sub2API opens `purchase_subscription_url` or a user-facing custom page iframe URL, it appends:
- `user_id`
- `token`
- `theme` (`light` / `dark`)
- `lang` (for example `zh` / `en`, used to pass the current UI language to the embedded page)
- `ui_mode` (fixed: `embedded`)

Example:
```text
https://pay.example.com/pay?user_id=123&token=<jwt>&theme=light&lang=zh&ui_mode=embedded
```

### 5) Failure handling recommendations
- Persist payment success and recharge success as separate states
- Mark payment as successful immediately after verified callback
- Allow retry for orders with payment success but recharge failure
- Keep the same `code` for retry, and use a new `Idempotency-Key`

### 6) Recommended `doc_url`
- View URL: `https://github.com/Wei-Shaw/sub2api/blob/main/docs/ADMIN_PAYMENT_INTEGRATION_API.md`
- Download URL: `https://raw.githubusercontent.com/Wei-Shaw/sub2api/main/docs/ADMIN_PAYMENT_INTEGRATION_API.md`
