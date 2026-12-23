# DRAFT — `message.whatsapp.v1` (not implemented)

This is a design draft only. The service does not accept WhatsApp jobs and does not publish the `message.whatsapp.v1` routing key. Final fields depend on the selected provider.

The common envelope is `schema_version`, `job_id`, `channel`, `type`, `to`, `app_name`, and `created_at`. A provider may require an approved template or may accept free text.

Template example:

```json
{
  "schema_version": 1,
  "job_id": "0193f6c3-0000-7000-8000-000000000001",
  "channel": "whatsapp",
  "type": "otp",
  "from": { "sender_id": "wa-main" },
  "to": "+6281234567890",
  "content": {
    "kind": "template",
    "template": { "name": "otp_code", "language": "id", "params": ["482913"] }
  },
  "app_name": "Example",
  "created_at": "2026-12-18T10:00:00Z"
}
```

The alternative text form is `{"kind":"text","body":"..."}`. A worker should mark a job `failed` with a safe `last_error` when its provider cannot accept the chosen content form. Before implementation, define sender validation, phone normalization, template approval behavior, payload limits, and a versioned schema.
