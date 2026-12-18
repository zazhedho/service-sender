# Sender Publisher Revamp Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn service-sender into a channel-neutral message publisher. It records each email request in Postgres together with an outbox row, a relay publishes the row to RabbitMQ, and callers read the job status that worker-sender later writes to the same table.

**Architecture:** The layout follows starter-kit (`cmd/api` → `internal/app` → `internal/router` modules with `wire.go`/`register.go`), without authkit. Two modules are built:
- `message` is the channel-neutral core: the `messages` and `message_outbox` tables, status reads, the outbox relay and retention.
- `email` is a channel module: send endpoints, templates, validation, the enqueue transaction, and MCP.

Channel modules call the `message` service directly to enqueue, so the transaction, outbox and idempotency logic exists once. One shared MCP server is built in `internal/app` and passed as `module.Deps.MCP`. Each module registers its own tools on it.

**Tech Stack:**
- Go 1.27, Gin, GORM with Postgres, `golang-migrate`
- `github.com/rabbitmq/amqp091-go`
- `github.com/zazhedho/gokit` and `github.com/zazhedho/logus`, at the versions pinned in `../starter-kit/go.mod`
- `github.com/modelcontextprotocol/go-sdk`
- `github.com/google/uuid` (v7)

**Spec:** `docs/superpowers/specs/2026-12-18-sender-publisher-revamp-design.md` (Indonesian). Read it fully before Task 1. Where this plan and the spec differ, the plan wins only on the points listed under "Deviations from spec".

**Reference project:** `../starter-kit`. Read its `AGENTS.md`, `README.md` and `docs/adding-a-module.md`. Copy code from it where a task says "port from starter-kit", then remove authkit, Redis and storage.

## Deviations from spec

- The health routes are `/healthcheck` (existing path, kept) and `/readyz`. The spec's `/healthz` is not added.

## Global Constraints

- **Repository and commits:** work on branch `refactor/sender-publisher` in this repo. Use Conventional Commits with no attribution lines. Stage files by path; never use `git add -A` or `git add .`, and never use `git stash`.
- **Starter-kit rules apply** (folder layout, naming, aliases, constructors, comments, error mapping, lifecycle flow), **except the cross-module import ban**: do not port `TestModulesDoNotImportEachOther` or `TestCrossModuleRuleDetectsViolations`. Channel modules may import `internal/services/message`. The core `message` module must never import a channel module.
- **"Old" or "ported from" code** means the pre-revamp version at commit `af33fb7`. Read it with `git show af33fb7:<path>`. Old files are deleted from the working tree in Tasks 1–2 and must not be kept on disk for later porting.
- **Never read `.env`.** Use fake values in tests and throwaway shells.
- **Module path:** keep `service-sender`, with `go 1.27` and no toolchain line. The Docker builder image is `golang:1.27-alpine`.
- **Config:** read only through `gokit.GetEnv`. Collect parse errors with `gokit.EnvErrors()`. Placeholder secrets fail startup unless `APP_ENV=development`.
- **No proxy is trusted by default** (`TRUSTED_PROXIES`). CORS uses `gokit.CORS(gokit.CORSOptions{})`.
- **Comments:** only for a security reason, a library or protocol quirk, or an ordering rule. At most 2 lines each.
- **Postgres integration tests** run only when `SERVICE_SENDER_TEST_DATABASE_URL` is set. **RabbitMQ integration tests** run only when `SERVICE_SENDER_TEST_RABBITMQ_URL` is set. Both are skipped otherwise.
- **Gate after every task:** `go build ./... && go vet ./... && go test -race -count=1 ./...` passes, and `gofmt -l .` prints nothing. From Task 2 onward, `make lint` also reports 0 issues.
- **Statuses**, exactly: `queued`, `published`, `processing`, `retrying`, `sent`, `failed`.
- **Channels:** only `email` now.
  - Routing key `message.email.v1`; queue `message.email`; DLQ `message.email.dlq`.
  - Exchange `messages` (direct, durable); dead-letter exchange `messages.dlx`.
- **Limits:**
  - at most 50 recipients per request
  - attachments at most 10 MiB decoded per request
  - `attachment bytes × recipients` at most 25 MiB
  - `subject` at most 200 characters; `text_body` at most 10000; `html_body` at most 50000
  - `idempotency_key` and `template_key` at most 100 characters
  - `app_name` at most 100 characters, with no `\r` or `\n`
  - `last_error` at most 1000 characters
- **Defaults:**
  - `EMAIL_RETENTION_DAYS=90`
  - `OUTBOX_BATCH_SIZE=100`, `OUTBOX_POLL_INTERVAL=1s`
  - outbox backoff `min(1s × 2^attempts, 5m)`, with a WARN log once `attempts >= 10`
  - retention runs hourly, 1000 rows per iteration
- **Never stored in `messages`:** email body, attachments, OTP code, reset URL. Outbox rows are deleted after the broker acks them.

## Review Focus

1. **RabbitMQ is down at startup or goes down mid-run.** The app still starts. `POST` still returns `202`. Jobs stay `queued` and are published once the broker is back. Tested in Task 3 and Task 5 (a publish failure leaves the row and backs off) and Task 4 (`TestAppStartsWithoutRabbitMQ`).
2. **Two concurrent requests use the same `idempotency_key` and recipient.** Exactly one job is created and both callers get the same `job_id`. Tested in Task 3 (repository race test).
3. **The same address is written differently**, for example `"A@X.com"` and `" a@x.com "` in one `to[]`. Only one job is created. Tested in Task 6.
4. **Shutdown while the relay is mid-batch.** The transaction either commits or rolls back as a whole. No outbox row is deleted without `published`, and none is lost. Tested in Task 4 (ctx canceled inside the publish).
5. **A rendered OTP or reset subject contains the code or URL**, for example because `template_data` injects `Subject`. The service ignores caller-supplied `Subject`/`AppName` keys in `template_data` for `otp` and `password_reset`, and the subject never contains the code or URL. Tested in Task 6.

---

### Task 1: Remove everything outside sending

**Files:**
- Delete: `internal/{domain,dto,interfaces,repositories,services,handlers/http}/{user,role,permission,menu,session,auth,otp,reset}` (only the subfolders that exist), plus:
  - For this repository's flat `internal/dto` package, delete `menu.go`, `otp.go`, `password_reset.go`, `permission.go`, `role.go` and `user.go`; keep `email.go`.
  - `middlewares/{auth,rate_limiter,password_reset_test}.go` and `middlewares/auth_test.go` (keep `cors`, `recovery`, `request_logger`, `ctx` and `api_key` until Task 2)
  - `pkg/security`, `pkg/storage`, `pkg/filter`, `infrastructure/media`, `infrastructure/database/redis.go`
  - `pkg/config/{otp,password_reset,app_conf}.go`
  - `migrations/00000*`
  - the `utils` files that become unused
- Modify: `internal/router/router.go` (keep only `NewRoutes` and `EmailRoutes`), `main.go`
- Modify: `internal/router/router_mailer_test.go` (remove the password-reset route test; keep the email route test)

- [ ] **Step 1:** Delete the files listed above. Remove the `OTPRoutes`, `PasswordResetRoutes`, `UserRoutes`, `RoleRoutes`, `PermissionRoutes`, `MenuRoutes` and `SessionRoutes` registrations, and the Redis/DB/migration and `CONFIG_ID`/`GetAppConf` startup in `main.go`. The email HTTP route and MCP keep working synchronously for now.
- [ ] **Step 2:** Run `go mod tidy`. Expected: minio, redis, golang-jwt and golang-migrate drop out of `go.mod`.
- [ ] **Step 3:** Run the gate. Expected: PASS.
- [ ] **Step 4:** Commit with `refactor: remove auth, otp, reset, redis and storage code`.

### Task 2: Starter-kit skeleton without modules

**Files:**
- Create:
  - `cmd/api/main.go`, `cmd/api/main_test.go`
  - `internal/app/{app.go,server.go,migrate.go,app_test.go}`
  - `internal/config/{config.go,load.go,validate.go,dotenv.go,config_test.go}`
  - `internal/router/{router.go,health.go,middleware.go,modules.go,router_test.go,routes_test.go}`
  - `internal/router/module/{module.go,lifecycle.go,lifecycle_test.go}`
  - `internal/infrastructure/database/{postgresql.go,postgresql_test.go}`
  - `internal/infrastructure/mcpserver/{server.go,server_test.go}`, ported from the old `internal/handlers/mcp/server.go`, without tools
  - `internal/config/{mcp.go,mcp_test.go}`, ported from `pkg/config/mcp.go`, without `Senders`
  - `internal/testutil/{pgtest,routertest}/`
  - `internal/architecture/*_test.go`
  - `Makefile`, `.golangci.yml`
- Delete: `main.go`, `server.go`, `server_test.go`, `internal/router/router.go` (old), `internal/router/router_mailer_test.go`, `middlewares/`, `pkg/`, `utils/`, `infrastructure/`, and all remaining old `internal/{dto,interfaces,services,handlers}` code (email and MCP). Later tasks port from git history (see Global Constraints).
- Modify: `Dockerfile` (build `./cmd/api`, builder `golang:1.27-alpine`)

After this task the service serves only health routes. The email endpoints come back in Task 7, and the MCP tools in Task 8.

**Interfaces:**
- Produces:
  - `module.Deps{Config config.Config; DB *gorm.DB; SQLDB *sql.DB; MCP *mcpsdk.Server; Lifecycle *module.Lifecycle}`. `MCP` is nil when `MCP_ENABLED=false`. Task 4 adds `Publisher *rabbitmq.Publisher`.
  - `mcpserver.New(cfg config.MCP) (*mcpsdk.Server, http.Handler)`. The handler wraps the streamable transport with the old bearer check (exactly one `Authorization` header, `Bearer`, SHA-256 + constant-time compare), cross-origin protection, `MaxRequestBodyBytes: 15 << 20`, and a 30s request timeout.
  - In `internal/app`, when MCP is enabled: bind `cfg.MCP.Addr` synchronously (a bind error fails startup), serve with the old timeouts (`ReadHeaderTimeout 10s`, `Read/Write 35s`, `Idle 60s`), and shut it down after the HTTP drain together with the main server.
  - `module.Entry{Name string; Register func(gin.IRouter, module.Deps) error}`
  - `router.New(module.Deps) (*gin.Engine, error)`
  - `config.FromEnv() config.Config` and `(config.Config) Validate() error`
  - Config sections: `App`, `HTTP`, `Database`, `Migrate`, `API{Key string}` (from `EMAIL_API_KEY`, at least 32 characters, and a placeholder fails outside development), `RabbitMQ{URL string}`, `Outbox{BatchSize int; PollInterval time.Duration}`, `Retention{Days int}`, `Email{}` (empty here, filled in Task 6) and `MCP{Enabled bool; Addr, ServerKey string}` (Task 8 adds `BrevoAPIKey`). Every env name is in spec §Konfigurasi.

- [ ] **Step 1: Write the failing tests** by porting from starter-kit:
  - `lifecycle_test.go` unchanged.
  - `config_test.go`: missing `DATABASE_URL`/`DB_*` fails `Validate`, and missing `RABBITMQ_URL` fails `Validate`.
  - `routes_test.go`: port starter-kit `TestRouteTable` (health routes plus every route of each entry in `modules`), so later tasks need no edit here. Port the alphabetical/unique check without the "modules is empty" fatal. In the duplicate-route test, add two module entries that both register `GET /api/duplicate`; health routes are outside `/api`, so a module cannot duplicate `/healthcheck`.
  - `health` test: `/readyz` returns 503 while draining and 503 when the DB ping fails.
  - `internal/app`: port starter-kit `TestRunMigrateOnlyDoesNotListen` with the migrate hook stubbed, so it needs no database and no `migrations/`.
  - `mcpserver`: port the old auth cases (missing, duplicated, wrong scheme and wrong key give 401; a correct key reaches the transport).
  - `app`: `TestMCPBindErrorFailsStartup` and `TestMCPDisabledLeavesDepsNil`.
- [ ] **Step 2:** Run `go test ./internal/... ./cmd/...`. Expected: FAIL to compile.
- [ ] **Step 3:** Port `internal/app`, `internal/router` root, `router/module`, `internal/config`, `database` and `testutil` from starter-kit.
  - `pgtest` migrates the test database with this project's `migrations/` through `golang-migrate`, not authkit's `kit.Migrate`.
  - Delete everything about authkit, Redis, storage, location, media and remote config.
  - Replace `authkit.RequestLogger()` with `requestLogger()` in `router/middleware.go`. It uses `logus.LogContext` with method, path, status, latency and client IP, and never logs bodies or headers.
  - `router.validate` requires DB, SQLDB and Lifecycle.
  - `modules.go` holds `var modules = []module.Entry{}`.
- [ ] **Step 4:** Port the starter-kit guards (all files in `internal/architecture`) with `modulePath = "service-sender"`.
  - Keep `knownLayers` as top-level names (`app, architecture, config, domain, dto, handlers, infrastructure, repositories, router, services, testutil`). `handlers` already covers `handlers/mcp`, and `infrastructure` covers `mcpserver`, `brevo` and `rabbitmq`.
  - Layers and folders appear gradually across Tasks 2–6, so the guards must pass on missing or empty folders:
    - `TestInternalLayersAreKnown` fails only on an unknown folder, never on a known layer that does not exist yet.
    - `moduleDirEntries` and the constructor walk treat `fs.ErrNotExist` as empty.
    - `TestMigrationsAreWellFormed` passes on a missing or empty `migrations/`; it still validates every file present.
  - Drop the cases that name authkit, storage, location or media.
  - Do not port the cross-module import guard (see Global Constraints).
  - Keep every structural test listed in starter-kit `AGENTS.md` §Hard rules.
- [ ] **Step 5:** Run the gate and `make lint`. Expected: PASS.
- [ ] **Step 6:** Commit with `refactor: adopt starter-kit app, config and router skeleton`.

### Task 3: Message domain, migration and repository

**Files:**
- Create:
  - `internal/domain/message/{entity.go,errors.go,status.go,channel.go,status_test.go,channel_test.go}`
  - `migrations/<UTC YYYYMMDDHHMMSS>_message_create_tables.{up,down}.sql`
  - `internal/repositories/message/{repository.go,repository_test.go}`

**Interfaces:**
- Produces, in `domainmessage`:
  - `type Channel string`, with `ChannelEmail Channel = "email"` and `var Channels = []Channel{ChannelEmail}`
  - `func (c Channel) RoutingKey() string` returns `"message." + c + ".v1"`
  - `func (c Channel) Queue() string` returns `"message." + c`
  - `type Status string` with the 6 constants
  - `func CanTransition(from, to Status) bool`
  - `func (s Status) Terminal() bool`
  - `type Job struct`: every `messages` column (spec §Skema DB), with `ID string`, `RequestHash []byte` and nullable timestamps as `*time.Time`. GORM table is `messages`.
  - `type OutboxEntry struct{ JobID, RoutingKey string; Payload []byte; Attempts int; NextTryAt, CreatedAt time.Time }`. Table is `message_outbox`.
  - `type NewMessage struct{ Job Job; Outbox OutboxEntry }`
  - `type OutboxResult struct{ JobID string; Published bool; NextTryAt time.Time }`
  - `var ErrNotFound`, `ErrIdempotencyConflict`
- Produces, in `repositorymessage`:
  - `NewRepository(db *gorm.DB) *Repository`
  - `Find(ctx, id string) (domainmessage.Job, error)`. A missing row returns `ErrNotFound`, and so does a malformed UUID.
  - `ProcessOutbox(ctx, limit int, now time.Time, fn func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error)`
  - `DeleteFinishedBefore(ctx, before time.Time, limit int) (int64, error)`
  - `Enqueue(ctx, []domainmessage.NewMessage) ([]domainmessage.Job, error)`. It returns one job per input, in order.

`Enqueue` runs one transaction. For each item with an `IdempotencyKey`, it selects the existing row on `(channel, idempotency_key, recipient)` `FOR UPDATE`:
- equal `RequestHash`: return that job and insert nothing for it
- different hash: return `ErrIdempotencyConflict` and roll back everything
- no row: insert the job and outbox row. On a unique violation (a concurrent insert), re-select and apply the same comparison.

Items without a key are always inserted.

- [ ] **Step 1: Write the failing tests.**
  - `TestCanTransition`: the full 6×6 matrix. True only for `queued→published`, `published→processing`, `processing→retrying|sent|failed` and `retrying→processing|failed`.
  - `TestChannelsMatchMigration`: reads the up migration and asserts that the `channel IN (...)` list equals `Channels`, and that the `status IN (...)` list equals the 6 statuses.
  - Repository (pgtest):
    - `TestProcessOutboxPublishes`: an acked row sets `status=published` and `published_at`, and the outbox row is gone.
    - `TestProcessOutboxPublishOnlyFromQueued`: a job already `processing` keeps its status, and the outbox row is still deleted.
    - `TestProcessOutboxFailureBacksOff`: a nack increments `attempts`, sets `next_try_at` from the result, and keeps the status `queued`.
    - `TestProcessOutboxSkipLocked`: two concurrent calls over 10 rows deliver each `JobID` to `fn` exactly once.
    - `TestProcessOutboxCtxCanceledInsideFn`: the transaction rolls back and all rows remain.
    - `TestDeleteFinishedBefore`: deletes only `sent`/`failed` rows older than `before`, at most `limit`. Old `queued`, `published`, `processing` and `retrying` rows remain.
  - `TestEnqueueWritesJobAndOutbox`
  - `TestEnqueueIdempotentSameHashReturnsExisting`
  - `TestEnqueueConflictRollsBackAll`: a 2-item batch where the second conflicts leaves no new rows.
  - `TestEnqueuePartialOverlapCreatesOnlyNew`
  - `TestEnqueueConcurrentSameKeyOneJob`: 2 goroutines produce exactly 1 row and both get the same ID.
- [ ] **Step 2:** Run `go test ./internal/domain/message/... ./internal/repositories/message/...` with `SERVICE_SENDER_TEST_DATABASE_URL` set. Expected: FAIL.
- [ ] **Step 3:** Write the migration exactly as spec §Skema DB.
  - Migration name ends `_message_create_tables`.
  - The down migration drops both tables.
  - `ProcessOutbox` selects `next_try_at <= now ORDER BY next_try_at LIMIT limit FOR UPDATE SKIP LOCKED` inside one transaction. It calls `fn`, then applies the results in the same transaction:
    - published: `UPDATE messages SET status='published', published_at=now, updated_at=now WHERE id=? AND status='queued'`, then `DELETE` the outbox row
    - not published: `attempts=attempts+1, next_try_at=result.NextTryAt`
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit with `feat(message): add message domain, schema and repository`.

### Task 4: RabbitMQ publisher

**Files:**
- Create: `internal/infrastructure/rabbitmq/{publisher.go,topology.go,publisher_test.go,publisher_integration_test.go}`
- Modify: `internal/config/{config.go,load.go,config_test.go}` (queue list), `internal/router/module/module.go` (add `Publisher *rabbitmq.Publisher` to `Deps`), `internal/app/app.go` (build the publisher, put it in `Deps`, close it after the lifecycle hooks and before the DB), `internal/config` (RabbitMQ section is already present)

**Interfaces:**
- Produces:
  - `config.RabbitMQ{URL string; Queues []config.Queue}` with `config.Queue{Name, RoutingKey string}`. `config.FromEnv` builds `Queues` from `domainmessage.Channels` (`Queue()`, `RoutingKey()`); config may import domain, but app, module and infrastructure may not. `internal/app` converts them to `[]rabbitmq.QueueSpec`. Test: `TestRabbitMQQueuesFromChannels` gives exactly `{message.email, message.email.v1}`.
  - `rabbitmq.New(url string, queues []rabbitmq.QueueSpec) *rabbitmq.Publisher`. It never blocks and never fails. It dials in a background loop with backoff 1s→30s.
  - `type QueueSpec struct{ Queue, RoutingKey string }`
  - `(*Publisher) Publish(ctx context.Context, routingKey, messageID string, body []byte) error`
  - `(*Publisher) Close(ctx context.Context) error`
- Behaviour:
  - `Publish` returns nil only after a broker ack.
  - It returns `rabbitmq.ErrUnavailable` when there is no connection, an error on nack, and `ctx.Err()` on cancel.
  - Messages are `persistent`, with `content_type=application/json`, `message_id=messageID`, `type=routingKey`, `timestamp=now`, and `mandatory=true`. An unroutable return is treated as a failure.
- Topology, declared on each (re)connect:
  - exchanges `messages` and `messages.dlx` (direct, durable)
  - for each QueueSpec, a quorum queue `Queue` with `x-dead-letter-exchange=messages.dlx`, bound to `messages` with `RoutingKey`
  - `Queue+".dlq"` (quorum), bound to `messages.dlx` with `RoutingKey`

- [ ] **Step 1: Write the failing tests.**
  - Unit: `TestPublishWithoutConnectionReturnsUnavailable`.
  - Integration:
    - `TestPublishDeclaresTopologyAndConfirms`: after publish, `message.email` holds 1 message with the right properties.
    - `TestPublishUnroutableFails`.
    - `TestReconnectAfterBrokerCloses`: close the connection from the server side, then publish succeeds within 35s.
  - App: `TestAppStartsWithoutRabbitMQ`: `RABBITMQ_URL` points to a closed port and `/readyz` is 200 with a test DB.
- [ ] **Step 2:** Run the tests. Expected: FAIL.
- [ ] **Step 3:** Implement with `amqp091-go`, one channel in confirm mode, using `PublishWithDeferredConfirmWithContext` and `NotifyReturn`. Serialize publishes on the channel with a mutex.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit with `feat(rabbitmq): add confirming publisher with topology and reconnect`.

### Task 5: Message module: status endpoint, relay, retention

**Files:**
- Create:
  - `internal/services/message/{service.go,ports.go,relay.go,retention.go,service_test.go,relay_test.go,retention_test.go}`
  - `internal/handlers/http/message/{handler.go,ports.go,handler_test.go}`
  - `internal/router/message/{wire.go,register.go,routes_test.go}`
  - `internal/handlers/http/shared/{apikey.go,apikey_test.go}`
- Modify: `internal/router/modules.go` (add `message`)

**Interfaces:**
- Consumes: `repositorymessage.Repository` from Task 3 and `*rabbitmq.Publisher` from Task 4, through ports.
- Produces:
  - In `servicemessage/ports.go`: `Repository{Find; ProcessOutbox; DeleteFinishedBefore; Enqueue}` (Task 3 signatures), `Publisher{Publish(ctx, routingKey, messageID string, body []byte) error}` and `EventSource{Events(ctx, providerMessageID string) ([]domainmessage.ProviderEvent, error)}`.
  - `domainmessage.ProviderEvent`, with the fields of the old `mailer.BrevoEmailEvent`. Add it to `internal/domain/message/entity.go`.
  - `(*Service) Enqueue(ctx, []domainmessage.NewMessage) ([]domainmessage.Job, error)`: delegates to the repository. Channel modules call this.
  - `(*Service) Status(ctx, id string) (domainmessage.Job, []domainmessage.ProviderEvent, error)`: fetches events only when `ProviderMessageID != ""` and `Options.EventSources[job.Channel]` is set. A provider error is returned wrapped, and the job is still returned.
  - `servicemessage.NewService(repo Repository, pub Publisher, opts Options) *Service`, with `Options{BatchSize int; PollInterval time.Duration; RetentionDays int; EventSources map[domainmessage.Channel]EventSource; Now func() time.Time}`. `EventSources` stays empty until Task 8.
  - `(*Service) Get(ctx, id string) (domainmessage.Job, error)`
  - `(*Service) RelayOnce(ctx) (int, error)` and `(*Service) RunRelay(ctx)`
  - `(*Service) PurgeOnce(ctx) (int64, error)` and `(*Service) RunRetention(ctx)`
  - Route: `GET /api/messages/:job_id`, behind `httpshared.RequireAPIKey(d.Config.API.Key)`.
  - `httpshared.RequireAPIKey(key string) gin.HandlerFunc` in `internal/handlers/http/shared/apikey.go`. It is created here because both `message` and `email` use it. It compares `X-API-Key` in constant time, and an empty configured key always rejects. Port the tests from the old `middlewares/api_key_test.go`.

- [ ] **Step 1: Write the failing tests.**
  - `TestRelayOnceAckPublishes` (fake repo and publisher): publishes each entry with its `RoutingKey` and `JobID`, and returns `Published=true`. Use routing key `message.fake.v1` to show the relay is channel-neutral.
  - `TestRelayOnceErrorBacksOff`: attempts 0 → `NextTryAt=now+1s`; attempts 3 → `now+8s`; attempts 20 → `now+5m`.
  - `TestRunRelayStopsOnCtx`.
  - `TestRelayLoopsImmediatelyWhenBatchFull`.
  - `TestPurgeOnceUsesRetentionDays`: `before == now - 90×24h`.
  - `TestStatusSkipsEventsWithoutProviderID` and `TestStatusUsesChannelEventSource` (a fake source registered for a fake channel is called; email with no source returns no events).
  - Handler:
    - `TestGetMessage200` returns `job_id`, `channel`, `type`, `recipient`, `status`, `attempts`, `provider_message_id`, `last_error`, `created_at`, `published_at`, `processing_at`, `sent_at` and `failed_at`. It never returns `request_hash` or `idempotency_key`.
    - `TestGetMessage404`
    - `TestGetMessage401WithoutKey`
  - Routes: `routes_test.go` pins `GET /api/messages/:job_id`.
- [ ] **Step 2:** Run the tests. Expected: FAIL.
- [ ] **Step 3:** Implement.
  - `wire.go` starts `RunRelay` and `RunRetention` in goroutines with a context cancelled from `Lifecycle.OnDrain`.
  - It registers `OnClose` hooks that wait for both goroutines.
  - The relay loop sleeps `PollInterval` when a batch is not full and loops immediately when it is.
  - Retention runs every hour, deleting 1000 rows per iteration until fewer than 1000 are deleted.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit with `feat(message): add status endpoint, outbox relay and retention`.

### Task 6: Email domain and service

**Files:**
- Create:
  - `internal/domain/email/{entity.go,errors.go,payload.go}`
  - `internal/dto/email/{send.go}`
  - `internal/services/email/{service.go,ports.go,templates.go,template_engine.go,render.go,hash.go,service_test.go}`
  - `internal/config/{email.go,email_test.go}`
- Port templates from the old `internal/services/email/templates.go` and `template_engine.go`.
- Add the `otp` and `password_reset` templates, porting the copy from `pkg/mailer/brevo_sender.go` `buildOTPMessage` and `buildPasswordResetMessage`.
- The keys are `campaign_default`, `info_default`, `notification_default`, `otp` and `password_reset`.

**Interfaces:**
- Consumes: the `domainmessage` types from Task 3 and `(*servicemessage.Service).Enqueue` from Task 5, through a port.
- Produces:
  - `domainemail.Sender{ID, Email, Name string}`
  - `domainemail.PayloadV1`, with JSON exactly as spec §Kontrak pesan: `schema_version`, `job_id`, `channel`, `type`, `from{email,name}`, `to`, `reply_to`, `subject`, `text_body`, `html_body`, `attachments[{name,content_base64}]`, `app_name`, `created_at`.
  - `domainemail.Attachment{Name string; Content []byte}`
  - Errors: `ErrSubjectRequired`, `ErrBodyRequired`, `ErrTemplateNotFound`, `ErrUnknownSender`, `ErrTooManyRecipients`, `ErrAttachmentsTooLarge`, `ErrInvalidResetURL`, `ErrInvalidAppName`, `ErrNoRecipients`.
  - DTOs, each with binding tags enforcing the Global Constraints limits:
    - `dtoemail.SendRequest`: fields as in spec §API HTTP, plus `Attachments []domainemail.Attachment` with `json:"-"`
    - `dtoemail.OTPRequest{To, Code string; ExpiresInMinutes int; AppName, SenderID, IdempotencyKey string}`
    - `dtoemail.PasswordResetRequest{To, ResetURL string; ExpiresInMinutes int; AppName, SenderID, IdempotencyKey string}`
  - Config: `config.Email{IdempotencySecret string; Senders []domainemail.Sender; DefaultSenderID, AppName string; ResetURLHosts []string}`. Parsing and validation of `EMAIL_VERIFIED_SENDERS` are ported from `pkg/config/mcp.go` `parseMCPSenders`. Validation:
    - the secret is at least 32 characters
    - `DefaultSenderID` is in Senders
    - placeholder values fail outside development
  - `serviceemail.Enqueuer{ Enqueue(ctx, []domainmessage.NewMessage) ([]domainmessage.Job, error) }` in `ports.go`, satisfied by `*servicemessage.Service`.
  - `serviceemail.NewService(enq Enqueuer, opts Options) *Service`, with `Options{Senders []domainemail.Sender; DefaultSenderID, AppName string; HashKey []byte; ResetURLHosts []string; AllowHTTPResetURL bool; NewID func() string; Now func() time.Time}`.
  - `(*Service) Send(ctx, dtoemail.SendRequest) ([]domainmessage.Job, error)`
  - `(*Service) SendOTP(ctx, dtoemail.OTPRequest) ([]domainmessage.Job, error)`
  - `(*Service) SendPasswordReset(ctx, dtoemail.PasswordResetRequest) ([]domainmessage.Job, error)`
  - `(*Service) Senders() []domainemail.Sender`

Service flow for every Send*:
1. Normalize recipients: trim, lowercase, dedupe in order. Return `ErrNoRecipients` if none remain and `ErrTooManyRecipients` above 50.
2. Resolve the sender: `SenderID`, or `DefaultSenderID` when empty. An unknown ID returns `ErrUnknownSender`.
3. Resolve `app_name`: the request value, or `AppName` when empty. It is validated.
4. Render once, then check `len(attachments total) × len(recipients) <= 25 MiB`.
5. For each recipient: create the job ID with `uuid.NewV7`. The payload's `type` is the request type: `otp` and `password_reset` for those endpoints. Marshal the payload and set `request_hash` (see below). The job has `status=queued`, `channel=email` and `subject=rendered subject`. The outbox entry gets `RoutingKey=ChannelEmail.RoutingKey()` and `NextTryAt=now`.

`request_hash` is HMAC-SHA256 with `HashKey` over a canonical JSON of the payload, excluding `job_id` and `created_at`. Attachments are represented by name plus the SHA-256 of their content.

For `otp` and `password_reset`, `template_data` keys `Subject` and `AppName` coming from the caller are dropped. `reset_url` must parse, use `https` (or `http` only when `AllowHTTPResetURL`), and match `ResetURLHosts` when that list is set.

- [ ] **Step 1: Write the failing tests.**
  - `TestSendOneJobPerRecipientDeduped`: `["A@X.com"," a@x.com ","b@x.com"]` gives 2 jobs.
  - `TestSendTooManyRecipients`: 51 recipients give `ErrTooManyRecipients`.
  - `TestSendAttachmentFanoutLimit`: 1 MiB × 26 recipients gives `ErrAttachmentsTooLarge`; 1 MiB × 25 passes.
  - `TestSendUnknownSender`.
  - `TestSendUsesDefaultSender`.
  - `TestAppNameRejectsNewline`.
  - `TestOTPSubjectExcludesCode`: code `482913`, with `template_data{"Subject":"482913"}` ignored. The subject does not contain `482913`; text_body does.
  - `TestResetURLRules`:
    - `http://` is rejected unless allowed
    - `javascript:` is rejected
    - a host outside `ResetURLHosts` is rejected
    - the subject does not contain the URL
  - `TestPayloadV1JSONShape`: the marshalled keys equal the spec list exactly.
  - `TestRequestHashKeyedAndStable`: same input gives the same hash, a different key gives a different hash, and a different code gives a different hash.
  - `TestJobNeverHoldsBodyOrCode`: the Job fields contain neither the code nor the body.
  - `TestSendPassesOneBatchToEnqueuer`: a fake `Enqueuer` receives all recipients in one call, each with `Channel=email`, `Status=queued` and `RoutingKey=message.email.v1`.
  - Config: `TestEmailConfigValidation`.
- [ ] **Step 2:** Run the tests. Expected: FAIL.
- [ ] **Step 3:** Implement as above.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit with `feat(email): add email enqueue service with templates and idempotency`.

### Task 7: Email HTTP endpoints

**Files:**
- Create: `internal/handlers/http/email/{handler.go,ports.go,handler_test.go}`, `internal/router/email/{wire.go,register.go,routes_test.go}`
- Modify: `internal/router/modules.go` (add `email`)

**Interfaces:**
- Consumes: `serviceemail.Service` methods from Task 6, through `ports.go`.
- Produces:
  - `POST /api/email/send`, `POST /api/email/otp`, `POST /api/email/password-reset`, all behind `httpshared.RequireAPIKey(d.Config.API.Key)` from Task 5.

Status mapping:

| Status | When |
|---|---|
| 202 | `{"jobs":[{"job_id","recipient","status"}]}` inside `gokit.Response` |
| 400 | binding or validation errors, plus every `domainemail.Err*` except the ones below |
| 401 | bad or missing key |
| 409 | `ErrIdempotencyConflict` |
| 500 | anything else, logged at ERROR; 4xx are logged at WARN |

The `X-App-Name` header is not read.

- [ ] **Step 1: Write the failing tests.**
  - `TestSend202` asserts the body shape.
  - `TestSend401`.
  - `TestSend409`.
  - `TestSend400Validation`: covers 201-character subject, invalid email and unknown `type`.
  - `TestOTP202`.
  - `TestPasswordReset400BadURL`.
  - `TestXAppNameHeaderIgnored`: header `X-App-Name: Evil` does not reach the service.
  - `routes_test.go` pins the 3 routes.
- [ ] **Step 2:** Run the tests. Expected: FAIL.
- [ ] **Step 3:** Implement. The handler maps errors through one `emailErrorResponse` and a `fail` helper, following the starter-kit media handler.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit with `feat(email): add send, otp and password-reset endpoints`.

### Task 8: MCP tools for message and email

**Files:**
- Create:
  - `internal/handlers/mcp/message/{tools.go,ports.go,tools_test.go}`
  - `internal/handlers/mcp/email/{tools.go,ports.go,tools_test.go}`. Port the attachment decoding and its limits from the old `internal/handlers/mcp/email.go`.
  - `internal/infrastructure/brevo/{events.go,events_test.go}`, ported from `pkg/mailer/brevo_api.go` `GetEmailStatus`. It returns its own `[]brevo.Event`, because infrastructure may not import domain.
- Modify:
  - `internal/router/message/wire.go`: when `BREVO_API_KEY` is set, wrap the Brevo client in a small adapter (in `wire.go`) that maps `brevo.Event` to `domainmessage.ProviderEvent` and satisfies `servicemessage.EventSource`, then put it in `EventSources[ChannelEmail]`. When `d.MCP != nil`, register the message tools.
  - `internal/router/email/wire.go`: when `d.MCP != nil`, register the email tools.
  - `internal/config/mcp.go`: add `BrevoAPIKey` (`BREVO_API_KEY`), as in the old config.

**Interfaces:**
- Consumes: `mcpserver` and `Deps.MCP` from Task 2, `(*servicemessage.Service).Status` from Task 5, and `(*serviceemail.Service).Send`/`Senders` from Task 6.
- Produces:
  - `mcpmessage.Register(server *mcpsdk.Server, svc Service)`
  - `mcpemail.Register(server *mcpsdk.Server, svc Service)`
- Tools:
  - `get_message_status` (message): input `job_id`. It returns the job fields as in Task 5 plus `events`. Any channel is accepted.
  - `list_email_senders` (email): unchanged.
  - `send_email` (email): same input plus attachments. It calls `Service.Send` and returns `jobs[{job_id,recipient,status}]`. The description says success means accepted and queued, not delivered.
  - The tool `get_email_status` no longer exists.

- [ ] **Step 1: Write the failing tests.**
  - `TestSendEmailToolReturnsJobs`
  - `TestSendEmailToolAttachmentLimits`: ported from the old tests.
  - `TestGetMessageStatusWithoutProviderIDSkipsEvents`
  - `TestGetMessageStatusIncludesEvents`
  - `TestGetMessageStatusNotFound`
  - `TestToolsNotRegisteredWhenMCPDisabled`
  - `TestBrevoEventsRequest`: an httptest server asserts the path, query (`messageId`) and `api-key` header.
- [ ] **Step 2:** Run the tests. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the tests. Expected: PASS.
- [ ] **Step 5:** Commit with `feat(mcp): register message and email tools on the shared server`.
### Task 9: Cleanup, contracts, docs and deploy files

**Files:**
- Delete: any old file still left over from before the revamp.
- Create:
  - `docs/contracts/worker-db.md`: ownership, grants SQL, conditional update examples and compatibility rule, from spec §Kontrak DB untuk worker
  - `docs/contracts/message.email.v1.md`, with `docs/contracts/message.email.v1.schema.json`
  - `docs/contracts/message.whatsapp.v1.md`: marked **DRAFT, not implemented**, from spec §Kontrak pesan
  - `docs/modules/message.md` and `docs/modules/email.md`: routes, env, operational notes
- Modify:
  - `README.md`: rewrite it to stand alone, with no history section
  - `.env.example`: one `# --- <section> ---` block per config section, and every variable from spec §Konfigurasi
  - `compose.yml`: new env and `ENABLE_DB` removed. Postgres and RabbitMQ stay external, as the owner provides them.
  - `.github/workflows/build.yml`: only if the build path changed

- [ ] **Step 1: Write the failing test.** Add `TestPayloadMatchesJSONSchema` in `internal/domain/email`. Using the standard library only (domain tests may import nothing else), it asserts that the schema's `required` keys and `properties` keys equal the JSON keys of a marshalled `PayloadV1`.
- [ ] **Step 2:** Run it. Expected: FAIL.
- [ ] **Step 3:** Write the docs and delete the leftovers.
  - `git grep -nE '(^|[^A-Z_])(SMTP|OTP|RESET|JWT|REDIS)_|ENABLE_DB' -- . ':!docs/superpowers'` prints nothing. `git grep` searches only tracked files, so the untracked `.env` is never read. The `[^A-Z_]` prefix keeps the new `EMAIL_RESET_URL_HOSTS` from matching.
- [ ] **Step 4:** Run the full gate, `make lint`, and `docker build .` from a `git archive HEAD` copy. Expected: all PASS, and the image builds.
- [ ] **Step 5:** Commit with `docs: add message contracts, module docs and deploy config`.

## Handoff

After Task 9, run the gate once more and paste its output into the PR description. Then request an independent review and a security review: the change touches input handling, secrets and infrastructure. Do not merge or deploy. Production needs Postgres and RabbitMQ provisioned first.
