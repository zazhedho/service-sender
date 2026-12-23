# Message module

The message module owns channel-neutral job status, the outbox relay, and retention. Email and future channel modules enqueue through the message service so job creation and outbox insertion share one database transaction.

## Route

| Method | Path | Auth | Response |
| --- | --- | --- | --- |
| `GET` | `/api/messages/:job_id` | `X-API-Key: <EMAIL_API_KEY>` | Job metadata and provider events when configured. |

The response omits `request_hash` and `idempotency_key`. A missing or malformed job UUID returns 404. Status values are `queued`, `published`, `processing`, `retrying`, `sent`, and `failed`.

## Configuration

- `DATABASE_URL` or `DB_*`: Postgres connection.
- `RABBITMQ_URL`: RabbitMQ connection; the publisher reconnects in the background.
- `OUTBOX_BATCH_SIZE` (100), `OUTBOX_POLL_INTERVAL` (1s), and `OUTBOX_PUBLISH_TIMEOUT` (10s): relay batch, idle poll interval, and per-publish/confirm timeout.
- `EMAIL_RETENTION_DAYS` (90): retention for completed jobs; valid range is 1–106751 days.
- `EMAIL_API_KEY`: API key for the status endpoint.
- `BREVO_API_KEY`: optional key for provider event lookup on jobs with `provider_message_id`.

The email queue is `message.email`, bound to routing key `message.email.v1` on the durable `messages` exchange. The dead-letter queue is `message.email.dlq`.

## Operations

The relay selects due outbox rows with `FOR UPDATE SKIP LOCKED`, publishes with broker confirms, and deletes a row only after an ack. Failed publishes increment attempts and back off from one second to five minutes. The relay logs a warning after ten attempts and continues retrying.

The API remains available when RabbitMQ is down. Requests still commit to Postgres and remain `queued`; readiness depends on the database, not RabbitMQ. The relay stops a batch after its first publish error, backs off that outbox row, and leaves later rows queued for a future tick. Publication is at least once. Workers must deduplicate by `job_id` and use the [worker DB contract](../contracts/worker-db.md) for conditional status updates.

Retention runs hourly in batches of 1000 and removes only `sent` and `failed` rows older than the configured retention period. Unfinished jobs are not deleted automatically. Provider events are fetched from Brevo on demand and are not stored in the database.
