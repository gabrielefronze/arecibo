# Arecibo

Self-contained multi-channel messenger hub. Connect Telegram, WhatsApp (and more later), merge the same person across networks, and read one unified timeline.

Arecibo ships as a **single static Go binary** with an embedded SQLite database and React UI. No external homeserver, broker, or database server.

## Requirements

- Go 1.26+ (whatsmeow). If you have an older Go, the toolchain will download automatically when `GOTOOLCHAIN=auto`.
- Node 20+ (only to build the web UI)

## Quick start

```bash
# Build frontend + binary
make build

# Or Go only (uses last built / placeholder UI until `make web`)
make build-go

# Run
./bin/arecibo --data-dir ./data --listen 127.0.0.1:8080

# Test mode (simulated Telegram + WhatsApp, auto-seeded)
make run-demo
# or: ./bin/arecibo --demo --data-dir ./data
```

Open http://127.0.0.1:8080

### Test / demo mode

With `--demo` (or `ARECIBO_DEMO=1`):

- Telegram and WhatsApp are **simulated** (no real credentials / QR)
- Demo accounts and contacts are seeded on startup
- Open **People → Alice Rivera** for a unified timeline across both channels

### Real networks

1. **Accounts** → add Telegram or WhatsApp → Login → Start  
2. Or add a **Mock** account without `--demo` for a single fake network

### Telegram credentials (not in the UI)

Get `api_id` / `api_hash` from https://my.telegram.org and put them in `.env` (or `data/.env`):

```bash
cp .env.example .env
# edit TELEGRAM_API_ID and TELEGRAM_API_HASH
```

Or pass flags / env vars:

```bash
export TELEGRAM_API_ID=…
export TELEGRAM_API_HASH=…
./bin/arecibo --data-dir ./data
# or
./bin/arecibo --telegram-api-id … --telegram-api-hash …
```

### Optional session encryption

```bash
ARECIBO_PASSPHRASE='your-secret' ./bin/arecibo --data-dir ./data
# or
./bin/arecibo --passphrase 'your-secret' --data-dir ./data
```

## Architecture

- `cmd/arecibo` — process entrypoint  
- `internal/connector` — `Connector` interface + manager; packages for `mock`, `telegram` (gotd), `whatsapp` (whatsmeow)  
- `internal/identity` — E.164 auto-merge + name-based suggestions  
- `internal/ingest` — persist normalized messages/contacts  
- `internal/timeline` — unified per-person timeline + send  
- `internal/api` — REST + WebSocket  
- `web/` — React UI, embedded via `go:embed`

## Docker

```bash
docker build -t arecibo .
docker run --rm -p 8080:8080 -v arecibo-data:/data arecibo
```

## Notes

- WhatsApp uses the unofficial multi-device protocol; accounts can be banned. Prefer a secondary number.  
- Telegram needs `TELEGRAM_API_ID` / `TELEGRAM_API_HASH` from https://my.telegram.org (via `.env`, env, or flags — not the UI).  
- Group chats are stored but excluded from the person timeline by default (`includeGroups=1` to include).
