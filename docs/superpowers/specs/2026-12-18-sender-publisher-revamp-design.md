# Revamp service-sender: publisher RabbitMQ dengan jejak pengiriman

Tanggal: 2026-12-18 · Status: draft, menunggu persetujuan owner · Pelaksana: Codex

## Maksud dan alasan

Owner ingin setiap project mudah dirawat dan bisa di-scale, dan bergerak ke arah microservice.
`service-sender` dipersempit sesuai namanya: **satu-satunya pintu untuk semua pengiriman email**
(email umum, OTP, reset password), tapi tidak lagi mengirim sendiri. Ia mencatat permintaan,
mempublish job ke RabbitMQ, dan menyajikan status. Pengiriman ke Brevo dikerjakan oleh
`worker-sender` (project terpisah, dibangun nanti) sebagai consumer, yang meng-update status di
DB yang sama.

Struktur dan alur kode mengikuti `starter-kit` (`cmd/api` → `internal/app`, modul berlapis,
`wire.go`/`register.go`), **tanpa** authkit dan tanpa fitur auth.

## Tujuan

- Satu API untuk semua jenis pengiriman email: umum, OTP, dan reset password.
- Permintaan dicatat di Postgres (jejak pengiriman) dan dipublish ke RabbitMQ secara andal.
  RabbitMQ yang mati tidak membuat permintaan hilang atau ditolak.
- Pemanggil langsung mendapat `202` + `job_id`, lalu bisa membaca status lewat HTTP atau MCP.
- Kontrak pesan antrian dan kontrak kolom DB untuk worker terdokumentasi dan berversi.
- Layout kode setara starter-kit, sehingga orang yang paham satu project bisa langsung paham project ini.
- Instance `service-sender` bisa ditambah tanpa koordinasi (relay outbox aman dijalankan paralel).

## Bukan tujuan

- Membangun `worker-sender`. Spec ini hanya mendefinisikan kontrak yang harus diikuti worker.
- Membuat, menyimpan, atau memverifikasi OTP dan token reset. Itu tugas service auth pemanggil.
- Kanal selain email (SMS, WhatsApp, push). Desain boleh memudahkannya, tapi tidak dibangun.
- Kampanye massal atau penjadwalan kirim.
- Dashboard atau UI.

## Anti-tujuan (dianggap gagal walau jalan)

- Kode OTP, token/link reset, isi email, atau lampiran tersimpan permanen di DB.
- Worker bisa mengubah skema atau kolom di luar kontraknya.
- Status bisa mundur (misalnya `sent` kembali ke `processing` karena pesan duplikat).
- Permintaan yang sudah dijawab `202` bisa hilang tanpa jejak.
- Kode auth, user, RBAC, atau session yang tersisa "untuk nanti".

## Batasan

- Go 1.27, Gin, Postgres, RabbitMQ (`github.com/rabbitmq/amqp091-go`), `gokit` dan `logus`
  (versi tag terbaru yang dipakai starter-kit). `authkit` tidak dipakai.
- Repo yang sama (`service-sender`), branch baru. CI/CD (GHCR multi-arch, deploy SSH ke VPS)
  tetap dipakai; perubahan deploy hanya env baru dan service pendukung.
- Production saat ini berjalan tanpa DB. Setelah revamp, Postgres dan RabbitMQ **wajib** ada.
  Owner yang menyiapkannya di VPS.
- Tidak ada pemanggil aktif endpoint lama (sudah dicek di workspace owner), jadi API boleh
  berubah tanpa masa transisi.

## Pendekatan yang dipertimbangkan

1. **Rombak di repo sekarang** (dipilih). Hapus kode auth dan DB lama, susun ulang ke layout
   starter-kit, tambah outbox dan publisher. Riwayat git, CI/CD, dan image tetap.
2. Repo baru dari salinan starter-kit. Ditolak: starter-kit terikat erat ke authkit; melepasnya
   sama besar kerjanya, ditambah CI/deploy dibuat ulang.
3. Pertahankan struktur lama, tambah publisher saja. Ditolak: tidak menjawab tujuan "mudah dirawat".

Keputusan turunan yang diambil owner dalam diskusi:

- **Hanya kirim**: service menerima kode/link yang sudah jadi dari pemanggil.
- **Ada DB untuk jejak dan status** (bukan Redis).
- **Worker menulis langsung ke DB yang sama** (bukan event status balik lewat RabbitMQ). Owner
  memilih ini dengan sadar. Mitigasi coupling-nya ada di "Kontrak DB untuk worker".

## Desain

### Yang dihapus

Semua ini dihapus beserta test, DTO, interface, migrasi, env, dan dokumentasinya:

- user, role, permission, menu, session, JWT, blacklist, login limiter, register rate limit
- pembuatan dan verifikasi OTP; request dan verify reset password (termasuk repo Redis-nya)
- `pkg/storage`, `infrastructure/media`, `pkg/filter`, `pkg/config/app_conf.go` (remote config),
  dan helper `utils` yang tidak terpakai lagi
- Redis (seluruhnya)
- pengiriman langsung ke Brevo (SMTP dan API) dari jalur kirim. Kode client Brevo hanya
  dipertahankan untuk **membaca event** (`get_email_status`) dan menjadi rujukan untuk worker.
- migrasi lama `000001`–`000003`. Diganti migrasi baru (lihat Skema DB). DB production saat ini
  tidak ada, jadi tidak ada data yang perlu dipindah.

### Yang dipertahankan atau dipindah

- Template email (`templates.go`, `template_engine.go`) dipindah ke modul email.
- MCP server: auth bearer, cross-origin protection, batas body, timeout, dan validasi
  `EMAIL_VERIFIED_SENDERS` tetap. Perilaku tool berubah (lihat MCP).
- Middleware API key (`X-API-Key`, constant-time) dipindah ke modul email.
- Healthcheck, ditambah readiness ala starter-kit (`/healthz` dan `/readyz`).

### Layout

Mengikuti starter-kit. Nama paket dan alias mengikuti konvensinya.

```
cmd/api/main.go                       flag -migrate-only, panggil internal/app
internal/app/{app.go,server.go,migrate.go}
internal/config/{config.go,load.go,validate.go,email.go,rabbitmq.go,mcp.go}
internal/domain/email/{entity.go,errors.go,status.go}
internal/dto/email/
internal/services/email/{service.go,ports.go,templates.go,template_engine.go}
internal/services/outbox/{relay.go,ports.go}
internal/services/retention/{cleanup.go,ports.go}
internal/repositories/email/          GORM: jobs, recipients-per-job, outbox
internal/handlers/http/email/{handler.go,ports.go}
internal/handlers/mcp/{server.go,email.go}
internal/router/{router.go,health.go,middleware.go,modules.go}
internal/router/module/               Deps + Lifecycle (salin dari starter-kit, tanpa authkit/storage)
internal/router/email/{wire.go,register.go,routes_test.go}
internal/infrastructure/database/     Postgres (GORM)
internal/infrastructure/rabbitmq/     koneksi, reconnect, publisher dengan confirms
internal/architecture/                guard yang relevan, disalin dari starter-kit
migrations/<UTC ts>_email_create_tables.{up,down}.sql
docs/contracts/email-job.v1.md        kontrak pesan + kontrak DB untuk worker
docs/modules/email.md
```

`module.Deps` berisi `Config`, `DB`, `SQLDB`, `Publisher`, dan `Lifecycle`. Relay outbox, cleanup
retensi, dan server MCP berjalan sebagai pekerjaan latar yang terdaftar di `Lifecycle`, supaya
shutdown ikut alur starter-kit: drain → HTTP shutdown → close hooks → tutup RabbitMQ → tutup DB.

### API HTTP

Semua endpoint (kecuali health) memakai `X-API-Key` (`EMAIL_API_KEY`).

```
POST /api/email/send            { type, to[], sender_id?, subject?, text_body?, html_body?,
                                  reply_to?, template_key?, template_data?, idempotency_key? }
POST /api/email/otp             { to, code, expires_in_minutes, app_name?, sender_id?, idempotency_key? }
POST /api/email/password-reset  { to, reset_url, expires_in_minutes, app_name?, sender_id?, idempotency_key? }
GET  /api/email/jobs/:job_id    status satu job
```

- Respons kirim: `202 Accepted` dengan `{ "jobs": [{ "job_id", "recipient", "status": "queued" }] }`.
  **Satu job per penerima.** Ini sama dengan perilaku sekarang yang mengirim ke Brevo per
  penerima, dan membuat status per penerima jelas. Batas penerima per request: 50.
- `otp` dan `password-reset` memakai template `otp` dan `password_reset`, dengan satu penerima.
- `app_name` diambil dari body. Header `X-App-Name` dihapus. `app_name` divalidasi: tidak boleh
  ada baris baru, maksimal 100 karakter.
- `reset_url` wajib `https://` (`http://` hanya diizinkan saat `APP_ENV=development`).
  Opsional: allowlist host lewat `EMAIL_RESET_URL_HOSTS`.
- `sender_id` memilih dari `EMAIL_VERIFIED_SENDERS`. Jika kosong, dipakai `EMAIL_DEFAULT_SENDER_ID`.
- **Idempotency:** `idempotency_key` unik per penerima. Untuk tiap penerima, `request_hash` =
  HMAC-SHA256 (kunci `EMAIL_IDEMPOTENCY_SECRET`) atas isi kanonik **pesan untuk penerima itu**
  (type, sender, recipient, subject, body hasil render, reply_to, nama dan hash lampiran). Kunci
  rahasia dipakai karena hash disimpan selama masa retensi: SHA-256 biasa atas OTP 6 digit bisa
  dibalik dengan mencoba semua kode. Saat request ulang dengan key yang sama, setiap penerima
  dievaluasi: hash sama → job lama dipakai; belum ada → job baru dibuat; hash beda → **seluruh
  request ditolak `409`** dan tidak ada yang dibuat (satu transaksi).
- Lampiran hanya lewat MCP, seperti sekarang (maksimal 10 MiB setelah decode). Karena lampiran
  disalin ke setiap job, total `ukuran lampiran × jumlah penerima` dibatasi 25 MiB per request.
  Lebih dari itu → `400`, dengan pesan untuk memecah request. Ini menjaga memori container dan
  ukuran transaksi.

### Status

| Status | Diset oleh | Arti |
|---|---|---|
| `queued` | service, saat request diterima (bersama baris outbox, satu transaksi) | tercatat, belum di RabbitMQ |
| `published` | service (relay), setelah publisher confirm | ada di antrian |
| `processing` | worker | sedang dikirim ke Brevo |
| `retrying` | worker | gagal sementara, akan dicoba lagi |
| `sent` | worker | diterima Brevo, `provider_message_id` tersimpan |
| `failed` | worker | gagal permanen atau percobaan habis |

Transisi yang sah:
`queued→published`, `published→processing`, `processing→retrying|sent|failed`,
`retrying→processing|failed`.
`sent` dan `failed` adalah status akhir. Matriks transisi berada di `domain/email/status.go` dan
dipakai di test. Worker menegakkannya lewat `WHERE status IN (...)` (lihat kontrak).

Status "delivered", "opened", dan seterusnya **tidak** disimpan. Event itu dibaca langsung dari
Brevo memakai `provider_message_id` saat diminta.

### Skema DB

Satu migrasi bernama `<UTC ts>_email_create_tables`:

```sql
CREATE TABLE email_jobs (
  id                  uuid PRIMARY KEY,           -- job_id, UUIDv7 dibuat service
  type                text NOT NULL,              -- campaign|info|notification|otp|password_reset
  sender_id           text NOT NULL,
  recipient           text NOT NULL,
  subject             text NOT NULL,
  template_key        text,
  idempotency_key     text,
  request_hash        bytea NOT NULL,
  status              text NOT NULL,
  attempts            int  NOT NULL DEFAULT 0,
  provider_message_id text,
  last_error          text,                       -- dipotong worker, maksimal 1000 karakter, tanpa isi email
  created_at          timestamptz NOT NULL,
  published_at        timestamptz,
  processing_at       timestamptz,
  sent_at             timestamptz,
  failed_at           timestamptz,
  updated_at          timestamptz NOT NULL,
  CONSTRAINT email_jobs_status_chk CHECK (status IN ('queued','published','processing','retrying','sent','failed'))
);
CREATE UNIQUE INDEX email_jobs_idem_uq ON email_jobs (idempotency_key, recipient) WHERE idempotency_key IS NOT NULL;
CREATE INDEX email_jobs_status_created_at_idx ON email_jobs (status, created_at);

CREATE TABLE email_outbox (
  job_id        uuid PRIMARY KEY REFERENCES email_jobs(id) ON DELETE CASCADE,
  payload       bytea NOT NULL,                   -- pesan v1 lengkap (JSON)
  attempts      int NOT NULL DEFAULT 0,
  next_try_at   timestamptz NOT NULL,
  created_at    timestamptz NOT NULL
);
CREATE INDEX email_outbox_next_try_idx ON email_outbox (next_try_at);
```

- `email_jobs` hanya berisi **metadata**. Isi email, lampiran, kode OTP, dan link reset hanya ada
  di `email_outbox.payload` sampai berhasil dipublish. Setelah itu **baris outbox dihapus**,
  sehingga data sensitif tinggal di DB hanya selama RabbitMQ belum menerimanya.
- Subject email OTP dan reset dirender dari template dan **tidak boleh** memuat kode atau link.
  Ada test yang memastikan ini.

### Relay outbox

- Loop di setiap instance: ambil hingga N baris dengan `next_try_at <= now()` memakai
  `FOR UPDATE SKIP LOCKED` dalam satu transaksi, publish dengan publisher confirms, lalu untuk
  yang di-ack: set `email_jobs.status='published', published_at=now()` **hanya jika** status
  masih `queued`, dan hapus baris outbox. Yang gagal atau di-nack: naikkan `attempts` dan atur
  `next_try_at` dengan backoff eksponensial (batas atas 5 menit). Outbox tidak pernah menyerah
  sendiri; peringatan di log setelah 10 percobaan.
- Interval polling bawaan 1 detik saat kosong, langsung lanjut saat batch penuh.
- Semantik pengiriman **at-least-once**: crash di antara confirm dan commit bisa membuat publish
  ganda. Worker wajib idempoten berdasarkan `job_id` (lihat kontrak).

### RabbitMQ

- Exchange `email` (direct, durable). Routing key `email.send.v1`.
- Queue `email.send` (durable, quorum), bound ke `email.send.v1`, dengan
  `x-dead-letter-exchange=email.dlx`. Queue `email.send.dlq` bound ke `email.dlx`.
- Pesan: `delivery_mode=persistent`, `content_type=application/json`, `message_id=job_id`,
  `type=email.send.v1`, `timestamp`.
- Publisher mendeklarasikan topologi saat start (idempoten). Retry dengan delay adalah urusan
  worker; publisher tidak mendefinisikan queue retry.
- Koneksi putus: relay berhenti mempublish dan mencoba sambung ulang dengan backoff. HTTP tetap
  menerima request, karena request masuk ke outbox. `/readyz` hanya bergantung pada DB.

### Kontrak pesan v1

Didokumentasikan di `docs/contracts/email-job.v1.md` beserta JSON Schema-nya. Contoh:

```json
{
  "schema_version": 1,
  "job_id": "0193f6c2-...",
  "type": "otp",
  "from": { "email": "no-reply@example.com", "name": "Example" },
  "to": "user@example.com",
  "reply_to": null,
  "subject": "Kode verifikasi Example",
  "text_body": "...",
  "html_body": "...",
  "attachments": [{ "name": "a.pdf", "content_base64": "..." }],
  "app_name": "Example",
  "created_at": "2026-12-18T10:00:00Z"
}
```

Template **dirender oleh service** sebelum publish. Worker hanya mengirim apa yang ada di pesan
dan tidak perlu tahu soal template. Perubahan yang tidak kompatibel → `schema_version` dan
routing key baru (`email.send.v2`).

### Kontrak DB untuk worker

- `service-sender` adalah **pemilik skema dan migrasi**. Worker tidak pernah menjalankan migrasi.
- Worker memakai role Postgres sendiri. Grant-nya ditulis di `docs/contracts/email-job.v1.md`
  sebagai SQL yang dijalankan operator (role dibuat di luar migrasi karena memerlukan password):
  ```sql
  GRANT SELECT ON email_jobs TO worker_sender;
  GRANT UPDATE (status, attempts, provider_message_id, last_error,
                processing_at, sent_at, failed_at, updated_at) ON email_jobs TO worker_sender;
  ```
- Worker meng-update dengan syarat transisi, misalnya:
  ```sql
  UPDATE email_jobs SET status='processing', processing_at=now(), attempts=attempts+1, updated_at=now()
  WHERE id=$1 AND status IN ('queued','published','retrying');
  ```
  `queued` ikut diizinkan karena pesan bisa tiba sebelum relay sempat menulis `published`.
  Nol baris ter-update pada job yang sudah `sent` atau `failed` → worker meng-ack pesan dan tidak
  mengirim ulang (idempoten).
- Perubahan skema yang menyentuh kolom kontrak harus kompatibel ke belakang (tambah dulu, hapus
  belakangan) dan dicatat di dokumen kontrak.

### MCP

- `list_email_senders`: tetap.
- `send_email`: membuat job lewat service yang sama dengan HTTP, lalu mengembalikan
  `jobs[{job_id, recipient, status}]`. Deskripsi tool diubah: sukses berarti **diterima untuk
  diantrikan**, bukan terkirim.
- `get_email_status`: input `job_id`. Mengembalikan status dari DB, dan jika
  `provider_message_id` ada dan `BREVO_API_KEY` diset, ditambah event Brevo seperti sekarang.
- Server MCP berjalan di listener kedua (`MCP_ADDR`), didaftarkan ke `Lifecycle` agar ikut
  shutdown.

### Retensi

Job retensi di service menghapus `email_jobs` yang **sudah selesai** (`status IN ('sent','failed')`)
dengan `created_at < now() - EMAIL_RETENTION_DAYS` (bawaan 90), berjalan tiap jam secara batch
(misalnya 1000 baris per iterasi). Job yang belum selesai (`queued`, `published`, `processing`,
`retrying`) tidak pernah dihapus otomatis, sehingga permintaan yang sudah dijawab `202` tidak bisa
hilang. Job yang macet dibiarkan terlihat untuk ditangani operator. Aman dijalankan paralel:
penghapusan bersifat idempoten.

### Konfigurasi

Dibaca lewat `gokit.GetEnv` dan divalidasi saat start, seperti starter-kit. Nilai placeholder
untuk secret membuat start gagal di luar development.

| Variabel | Keterangan |
|---|---|
| `APP_ENV`, `APP_NAME`, `PORT`, `TRUSTED_PROXIES` | seperti starter-kit (tidak ada proxy yang dipercaya secara bawaan) |
| `DATABASE_URL` atau `DB_*`, `RUN_MIGRATION` (bawaan `true`) | Postgres |
| `RABBITMQ_URL` | wajib |
| `EMAIL_API_KEY` | wajib, minimal 32 karakter |
| `EMAIL_IDEMPOTENCY_SECRET` | wajib, minimal 32 karakter; kunci HMAC untuk `request_hash` |
| `EMAIL_VERIFIED_SENDERS`, `EMAIL_DEFAULT_SENDER_ID` | daftar sender (format sekarang) dan sender bawaan |
| `EMAIL_APP_NAME` | nama aplikasi bawaan untuk template |
| `EMAIL_RESET_URL_HOSTS` | opsional, allowlist host `reset_url` |
| `EMAIL_RETENTION_DAYS` | bawaan 90 |
| `OUTBOX_BATCH_SIZE`, `OUTBOX_POLL_INTERVAL` | bawaan 100 dan 1s |
| `MCP_ENABLED`, `MCP_ADDR`, `MCP_SERVER_KEY`, `BREVO_API_KEY` | seperti sekarang |

Semua env SMTP, OTP, RESET, JWT, Redis, dan login dihapus. `.env.example` dan README diperbarui.

### Deploy

- `compose.yml` di repo: service `service_sender` mendapat env baru. Postgres dan RabbitMQ
  disediakan owner di VPS (di luar repo atau sebagai service compose terpisah, keputusan owner
  saat deploy). Workflow CI/CD tidak berubah selain yang dibutuhkan build.
- Dockerfile memakai `golang:1.27-alpine`, dan migrasi tetap disalin ke image.

### Pengujian

- Domain: matriks transisi status.
- Service: fake repository dan fake publisher. Mencakup render template, satu job per penerima,
  idempotency (sama → job lama, sebagian baru → job baru hanya untuk penerima baru, beda → 409
  tanpa job dibuat), batas 25 MiB lampiran × penerima, retensi tidak menghapus job yang belum selesai, validasi `reset_url` dan `app_name`, dan
  subject OTP/reset tanpa kode atau link.
- Handler HTTP: kode status (202, 400, 401, 409, 404) dan bentuk respons. Router:
  `routes_test.go` mengunci daftar route.
- Repository dan relay: test integrasi Postgres (aktif bila `SERVICE_SENDER_TEST_DATABASE_URL`
  diset). Mencakup `SKIP LOCKED` dengan dua relay paralel tanpa publish ganda dalam kondisi
  normal, penghapusan outbox setelah ack, dan backoff saat nack.
- Publisher: test integrasi RabbitMQ (aktif bila `SERVICE_SENDER_TEST_RABBITMQ_URL` diset) untuk
  topologi, confirms, dan sambung ulang.
- MCP: test yang ada diadaptasi ke perilaku baru.
- Guard arsitektur dari starter-kit yang relevan (arah import, bentuk modul router, domain punya
  `entity.go`/`errors.go`, service dan handler punya test).
- Gate: `go build ./... && go vet ./... && go test -race -count=1 ./...`, `gofmt -l .` kosong,
  dan linter jika `.golangci.yml` dibawa dari starter-kit.

## Diserahkan ke pelaksana

- Pembagian file di dalam modul dan nama fungsi.
- Cara reconnect RabbitMQ (library recovery atau loop sendiri), selama perilakunya sesuai di atas.
- Bentuk persis respons error, mengikuti pola `gokit` response yang dipakai starter-kit.
- Guard arsitektur mana yang disalin, selama yang disebut di Pengujian ada.
- Urutan commit. Disarankan: (1) hapus kode auth/Redis/storage, (2) layout starter-kit dengan
  modul email yang masih kosong, (3) DB dan outbox, (4) publisher, (5) MCP, (6) docs.
