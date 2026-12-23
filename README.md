# service-sender

`service-sender` accepts email requests, records one job per recipient in PostgreSQL, and publishes messages to RabbitMQ through a transactional outbox. Workers consume `message.email.v1`, send through their configured provider, and update job status in the shared `messages` table.

The API returns `202 Accepted` when a request is durably queued. This does not mean the email was delivered. Publishing is at least once, so workers must handle duplicate `job_id` values idempotently.

## Requirements

- Go 1.27 or newer.
- PostgreSQL and RabbitMQ, provisioned outside this repository.
- Docker for building the production image.

## Run locally

Copy `.env.example` to `.env`, then set the database URL or DB connection fields, RabbitMQ URL, API key, idempotency secret, and verified sender list. The example uses development mode and fake values.

```sh
cp .env.example .env
go run ./cmd/api
```

The API uses `PORT` (8080 in the example). MCP is disabled by default. Configure `MCP_ENABLED`, `MCP_ADDR`, and `MCP_SERVER_KEY` to enable it.

Health routes:

- `GET /healthcheck` checks that the process is alive.
- `GET /readyz` checks database readiness and returns 503 while the service is draining.

## HTTP API

All API routes require `X-API-Key: <EMAIL_API_KEY>` except health routes.

| Method | Route | Purpose |
| --- | --- | --- |
| `POST` | `/api/email/send` | Queue campaign, info, or notification email for up to 50 recipients. |
| `POST` | `/api/email/otp` | Queue a one-time-code email. |
| `POST` | `/api/email/password-reset` | Queue a password-reset email. |
| `GET` | `/api/messages/:job_id` | Read job status and available provider events. |

Example:

```sh
curl -X POST http://localhost:8080/api/email/send \
  -H 'Content-Type: application/json' \
  -H "X-API-Key: $EMAIL_API_KEY" \
  -d '{"type":"info","to":["person@example.com"],"subject":"Account update","text_body":"Your account was updated."}'
```

The send request accepts `type`, `to`, `sender_id`, `subject`, `text_body`, `html_body`, `reply_to`, `template_key`, `template_data`, and `idempotency_key`. The type must be `campaign`, `info`, or `notification`. Without `template_key`, the service queues the supplied text and HTML as-is; it does not fill a missing body from a default template. Provide text or HTML content. Limits are 50 recipients, 200 subject characters, 10,000 text characters, 50,000 HTML characters, and 100 characters for template and idempotency keys.

OTP and password-reset requests accept one recipient, an optional `app_name` and `sender_id`, and an optional `idempotency_key`. Generic sends cannot use the `otp` or `password_reset` template keys; use the dedicated endpoints. Password-reset URLs must use HTTPS outside development and must match `EMAIL_RESET_URL_HOSTS`, which is required outside development. HTTP reset URLs are accepted only when `APP_ENV=development`.

Each recipient gets a separate job. Recipients are trimmed, lowercased, and deduplicated in request order. A successful response contains `jobs` with `job_id`, `recipient`, and `status`. Reusing an idempotency key with the same request returns the existing job; reusing it with different content returns 409 for the entire request.

Built-in template keys are `campaign_default`, `info_default`, `notification_default`, `otp`, and `password_reset`. The first three are optional on generic sends; `otp` and `password_reset` are reserved for their dedicated endpoints. Template values are rendered before enqueueing. See [the email module guide](docs/modules/email.md) for template fields and operational behavior.

## Message flow and retention

The request transaction inserts message metadata and a complete JSON payload into `message_outbox`. A relay publishes to RabbitMQ with publisher confirms, with each publish bounded by `OUTBOX_PUBLISH_TIMEOUT` (10 seconds by default). It removes an outbox row only after an ack. On the first publish error in a batch, it backs off that row and leaves later rows for the next tick. If RabbitMQ is unavailable, the API still accepts durable requests and the relay retries with exponential backoff up to five minutes.

Email bodies, attachments, OTP codes, and reset URLs are held in the outbox only until RabbitMQ confirms publication. The `messages` table stores metadata, not message bodies. Completed jobs in `sent` or `failed` are retained for `EMAIL_RETENTION_DAYS` (90 by default); unfinished jobs are never removed automatically.

Workers use the database contract in [docs/contracts/worker-db.md](docs/contracts/worker-db.md). Email payloads follow [message.email.v1](docs/contracts/message.email.v1.md). WhatsApp is documented as a draft only.

## MCP

When enabled, one shared MCP server registers tools from each module:

- `list_email_senders` lists the operator-configured verified senders.
- `send_email` queues email through the same service as the HTTP API. Success means accepted and queued, not delivered. Attachments are Base64 and limited to 10 MiB decoded per request; attachment bytes multiplied by recipients may not exceed 25 MiB.
- `get_message_status` reads a job and provider events when configured.

The MCP endpoint is `/mcp` and requires `Authorization: Bearer <MCP_SERVER_KEY>`. When enabled, `MCP_SERVER_KEY` must be at least 32 characters and cannot be a placeholder outside development. The default `MCP_ADDR=127.0.0.1:8081` binds loopback, so a containerized MCP server is unreachable from outside the container; Compose sets `0.0.0.0:8081`. `BREVO_API_KEY` enables Brevo event lookup; it is optional. MCP shares the service's sender list and queue behavior.

## Configuration

`.env.example` lists every environment variable read by the service, grouped by config section. Important settings:

- `DATABASE_URL` or `DB_HOST`, `DB_PORT`, `DB_USERNAME`, `DB_PASS`, and `DB_NAME` configure PostgreSQL.
- `RABBITMQ_URL` configures RabbitMQ.
- `EMAIL_API_KEY` protects HTTP API routes and must contain at least 32 characters.
- `EMAIL_IDEMPOTENCY_SECRET` is the HMAC key for request hashes and must contain at least 32 characters.
- `EMAIL_VERIFIED_SENDERS` is a JSON array of unique `{id,email,name}` objects. `EMAIL_DEFAULT_SENDER_ID` must match one entry.
- `EMAIL_APP_NAME` overrides `APP_NAME` in built-in templates.
- `EMAIL_RESET_URL_HOSTS` is the comma-separated allowlist for reset URLs and is required outside development.
- `OUTBOX_PUBLISH_TIMEOUT` bounds each RabbitMQ publish and confirm wait; default `10s`.
- When MCP is enabled, `MCP_SERVER_KEY` must have at least 32 characters; placeholders are rejected outside development.
- `RUN_MIGRATION` defaults to true. Disable it when migrations are managed separately.

Placeholder secrets are rejected outside development. Keep real values in a secret manager or an untracked `.env` file.

## Local checks

```sh
go build ./...
go vet ./...
go test -race -count=1 ./...
gofmt -l .
make lint
make hook-install
```

The installed Git hooks run `make lint` on commit and `make lint && make test` on push.

PostgreSQL and RabbitMQ integration tests run when `SERVICE_SENDER_TEST_DATABASE_URL` and `SERVICE_SENDER_TEST_RABBITMQ_URL` are set. They are skipped when the corresponding variable is unset.

## Docker deployment

PostgreSQL and RabbitMQ are external dependencies. On the VPS, Compose lets the container reach host PostgreSQL with `DB_HOST=host.docker.internal`; set `DB_SSLMODE=require` because the server certificate is self-signed and `verify-full` cannot validate it. Set `DB_USERNAME=service_sender` for both service-sender and worker-sender. The worker must not run migrations. Compose maps `host.docker.internal` to the host gateway.

Compose publishes the API and MCP ports only on `127.0.0.1`; the container MCP listener uses `0.0.0.0:8081`. `stop_grace_period` is 30 seconds to cover the 5-second shutdown delay, 15-second HTTP shutdown timeout, and margin for relay drain.

Then start the service:

```sh
docker compose pull
docker compose up -d
docker compose logs -f service_sender
```

Compose publishes the API and MCP ports only on `127.0.0.1`; place a trusted reverse proxy in front of the API as needed. Keep MCP protected by its bearer key and network controls. The container runs as a non-root user and runs migrations at startup unless `RUN_MIGRATION=false`.
