# Email module

The email module validates recipients, selects an operator-verified sender, renders templates, computes an HMAC request hash, and enqueues one message job per normalized recipient. It does not send directly to Brevo. A worker consumes `message.email.v1` and performs delivery.

## Routes

Every route uses `X-API-Key: <EMAIL_API_KEY>`.

| Method | Path | Purpose |
| --- | --- | --- |
| `POST` | `/api/email/send` | Send a campaign, info, or notification message. |
| `POST` | `/api/email/otp` | Queue an OTP message using the `otp` template. |
| `POST` | `/api/email/password-reset` | Queue a reset message using the `password_reset` template. |

All successful requests return 202 with `jobs[{job_id, recipient, status}]`. This confirms durable enqueueing, not provider acceptance or delivery. Invalid input returns 400, missing/invalid API keys return 401, and an idempotency conflict returns 409. The `X-App-Name` header is ignored; `app_name` is accepted only in the OTP and password-reset JSON bodies.

## Configuration

- `EMAIL_API_KEY`: API key for HTTP endpoints; at least 32 characters.
- `EMAIL_IDEMPOTENCY_SECRET`: HMAC-SHA256 key; at least 32 characters and not a placeholder outside development.
- `EMAIL_VERIFIED_SENDERS`: strict JSON array of unique `{id,email,name}` senders. Addresses must be bare email addresses; the operator verifies them with the provider.
- `EMAIL_DEFAULT_SENDER_ID`: ID of one configured sender. A request may select a different configured ID with `sender_id`.
- `EMAIL_APP_NAME`: default template name; falls back to `APP_NAME`.
- `EMAIL_RESET_URL_HOSTS`: comma-separated host allowlist for reset URLs; required outside development.
- `APP_ENV`: HTTP reset URLs are allowed only in `development`; otherwise reset links must use HTTPS.

## Templates and limits

Template keys: `campaign_default`, `info_default`, `notification_default`, `otp`, and `password_reset`. Without a template key, generic sends use the supplied content as-is, including an empty text or HTML body when the other body is supplied. The first three templates are optional for generic sends and support `Subject`/`AppName` plus their template-specific values: `Headline`, `Message`, `CTAURL`, `CTALabel`; `Title`, `Message`, `Reference`; and `Title`, `Message`, `Timestamp`, `ActionURL`, `ActionLabel`, respectively. Generic sends reject `otp` and `password_reset`; those keys are used only by the dedicated endpoints. OTP and reset templates use trusted app name data and ignore caller-supplied `Subject` or `AppName` template values.

Requests support up to 50 recipients. Addresses are trimmed, lowercased, and deduplicated in order. Subject, text, and HTML limits are 200, 10,000, and 50,000 characters. Decoded attachments are limited to 10 MiB per request, and attachment bytes multiplied by recipient count may not exceed 25 MiB. Attachments are accepted through MCP only.

The same `idempotency_key` and same rendered request returns the existing job for each recipient. A different request hash for any recipient rejects the whole transaction with 409. The HMAC makes low-entropy content such as OTP codes infeasible to recover from the stored request hash.

## Data and delivery

`messages` stores job metadata and status. Rendered bodies, attachment bytes, OTP codes, and reset URLs are stored in the outbox payload until RabbitMQ confirms publication; then the outbox row is deleted. The email payload contract is [message.email.v1](../contracts/message.email.v1.md).
