# KIITPulse — production deployment runbook

State: the deployment package exists and its compose syntax is validated
(`docker compose config`). **Nothing has been deployed.** Hosting, domain,
SMTP and LiveKit accounts are Vansh's decisions (options compared below);
this runbook is what to run once those exist.

## Shape of the deployment

One small VPS runs everything:

```
phone ──HTTPS/WSS──> Caddy (TLS) ──> backend (Go) ──> Redis
phone ──WSS────────> Caddy ──> LiveKit signalling      (voice profile only)
phone ──UDP/TCP────> LiveKit media 7882/udp, 7881/tcp  (voice profile only)
backend ──SMTP─────> mail relay (sign-in codes)
```

- `infra/docker-compose.prod.yml` — Caddy + backend + Redis, LiveKit
  behind `--profile voice`. Only 80/443 (and voice media ports) publish.
- `infra/Caddyfile` — automatic Let's Encrypt TLS, HTTPS + WSS proxy,
  security headers. No manual certificates.
- `infra/env.prod.example` — every environment variable, documented.
  Copy to `.env.prod` (gitignored, `chmod 600`).
- `infra/livekit.yaml` — SFU config; keys come from env, never the file.

Voice is off unless **both** the compose profile is started **and**
`KIITPULSE_VOICE_ENABLED=1` with LiveKit vars set. Keep it off until
voice audio has been heard on a physical phone; the app shows
"Voice stages are off on this deployment" meanwhile, which is the truth.

## Before you start (accounts/decisions)

1. **Domain** you control, with DNS you can edit. The API lives at e.g.
   `api.<domain>`, voice signalling at `voice.api.<domain>`, and the
   privacy policy / account-deletion pages need public URLs too
   (see `docs/STORE_LISTING.md`).
2. **VPS** (options below), Ubuntu/Debian, Docker + compose plugin.
3. **SMTP relay** for sign-in codes, with SPF/DKIM/DMARC on the sending
   domain. Without this, sign-in returns 503 — by design.
4. **Moderator rolls** (`KIITPULSE_MODERATOR_ROLLS`) and someone who
   actually reads the report log.
5. Optional, later: **LiveKit** — self-hosted on the same box (profile
   above) or LiveKit Cloud keys.

## Deploy

```bash
# On the VPS
git clone https://github.com/Ekonop/kiitpulse.git && cd kiitpulse
git checkout feat/complete-mvp   # or main, once merged
cp infra/env.prod.example .env.prod
chmod 600 .env.prod
# Fill in: KIITPULSE_DOMAIN, JWT secret, Redis password, SMTP vars.
# Generate secrets: openssl rand -hex 32
$EDITOR .env.prod

# DNS: A/AAAA for <domain> and voice.<domain> -> this host, BEFORE start
# (Caddy needs it to issue certificates).

docker compose -f infra/docker-compose.prod.yml --env-file .env.prod \
  up -d --build

# Verify
curl -s https://<domain>/healthz     # {"status":"ok",...}
curl -s https://<domain>/config      # {"voice_enabled":false}
docker compose -f infra/docker-compose.prod.yml ps   # all healthy
docker compose -f infra/docker-compose.prod.yml logs -f backend
```

Then build the app against it:

```bash
cd apps/mobile
flutter build appbundle --release \
  --dart-define=PULSE_BACKEND=live \
  --dart-define=PULSE_API_URL=https://<domain>
```

Smoke test with a real @kiit.ac.in mailbox: request a code, sign in,
create a topic, send a message. That proves SMTP, TLS, WSS and Redis in
one pass. Do not skip it — none of that path has run in production yet.

### Enabling voice (later, after a device test)

```bash
# .env.prod: KIITPULSE_VOICE_ENABLED=1, KIITPULSE_LIVEKIT_URL=wss://voice.<domain>,
# KIITPULSE_LIVEKIT_KEY/_SECRET = a generated pair (openssl rand -hex 32 for secret)
docker compose -f infra/docker-compose.prod.yml --env-file .env.prod \
  --profile voice up -d
curl -s https://<domain>/config      # {"voice_enabled":true}
# Firewall: 7881/tcp and 7882/udp must be open for media.
```

### Play reviewer access (only during review)

Set `KIITPULSE_REVIEWER_EMAIL` (a reserved roll that is not a real
student, e.g. `999999999@kiit.ac.in`) and `KIITPULSE_REVIEWER_OTP`
(random 6 digits) in `.env.prod`, restart the backend, and put both in
Play Console → App access notes with instructions ("enter this email,
tap Email me a code, then enter this code — no mail is sent"). Every
reviewer sign-in is audit-logged (`auth: reviewer sign-in`). **Unset
both and restart as soon as review finishes.** Exactly one set = the
server refuses to start, on purpose.

## Operations

- **Logs:** `docker compose ... logs -f backend` (json-file, rotated
  10 MB × 3). Watch for `reviewer sign-in`, OTP delivery errors, and
  `redis unreachable`.
- **Moderation:** reports land in Redis `kiit:mod:reportlog` (30-day
  TTL); 3 distinct reporters auto-hide a message. Reading/acting on the
  log is a human job — assign it before launch, not after.
- **Redis persistence:** AOF on a named volume. It holds the radar,
  24h messages, block lists and the report log. Losing it loses
  moderation state. Back up the volume (and `.env.prod`, and the Caddy
  data volume) off-box, e.g. nightly:
  `docker run --rm -v kiitpulse_redis-data:/data -v $PWD:/backup alpine tar czf /backup/redis-$(date +%F).tgz -C /data .`
  then copy `/backup` somewhere that is not this VPS. Test a restore
  once before you need it.
- **Updates:** `git pull && docker compose ... up -d --build`. The
  backend is stateless apart from Redis; brief socket drops reconnect.
- **Secret rotation:** JWT secret rotation signs everyone out (12h
  sessions, acceptable). Redis password rotation = update `.env.prod`,
  restart redis + backend together.
- **Firewall:** 22 (SSH, key only), 80, 443; +7881/tcp, 7882/udp if
  voice. Nothing else. Redis/backend ports are never published.

## Hosting options (cheapest realistic first)

Prices checked December 2026 from secondary sources and **not verified
on the providers' own pages** — confirm before buying; VPS pricing moved
several times in 2026. The workload is tiny (one Go binary + Redis);
2 vCPU / 4 GB is comfortable, 1 GB would probably do without voice.

| Option | Rough cost | Notes |
|---|---|---|
| Hetzner Cloud CX22-class (2 vCPU/4 GB, EU/SG) | ~€4–5/mo + ~€0.50 IPv4, ex-VAT (unverified; CX plans were reported sold out/restructured in late 2026, orderable plans may cost more) | Cheapest realistic. Singapore region closest to KIIT. Card/PayPal, ID check possible. |
| DigitalOcean Basic (Bangalore) | ~$6/mo for 1 GB (unverified) | India region = lowest latency to campus; simple, pricier per GB. |
| Vultr / Linode entry VPS | ~$5–6/mo (unverified) | Similar shape; check Mumbai/Delhi availability. |
| Oracle Cloud Always Free (ARM) | $0 if you get capacity (unverified) | Free but capacity is famously scarce and accounts get reclaimed; fine for a closed test, risky as the only production box. |
| Fly.io / Railway / Render | usage-based, roughly $5–15/mo at this size (unverified) | No box to patch, but WebSocket + Redis + UDP voice media fit awkwardly; voice basically forces a VPS or LiveKit Cloud. |

Recommendation: one Hetzner-class VPS (Singapore) or DigitalOcean
Bangalore if latency matters more than ~₹200/mo. Everything above runs
the same compose file; nothing here locks you in.

### SMTP options

Sign-in codes are the only mail. Free tiers (Dec 2026, unverified):
Brevo ~300/day, Resend 3,000/month (100/day cap). Either covers a campus
launch; Brevo's daily headroom survives a signup spike better. Paid
starts around $9–20/mo if volume grows. You need a domain you control
for SPF/DKIM either way — sending from a free-mail address will land in
spam. SMTP settings go in `KIITPULSE_SMTP_*` (host/port/user/pass/from).

### LiveKit options (only if voice ships)

- **Self-hosted** on the same VPS via `--profile voice`: $0 extra,
  you own UDP/media debugging. Fine at campus scale.
- **LiveKit Cloud:** free Build tier (~5,000 WebRTC participant-min/mo,
  hard caps), Ship from ~$50/mo (Dec 2026, unverified). Then set
  `KIITPULSE_LIVEKIT_URL` to their `wss://` URL and skip the profile.
  The $50 jump is why self-hosting is the default recommendation here.

## Not verified yet (honest list)

- This compose stack has never run end-to-end (syntax validated only;
  image pulls failed on the dev laptop's DNS).
- Caddy cert issuance, WSS through Caddy, and LiveKit media through a
  real firewall/NAT are untested.
- SMTP delivery to @kiit.ac.in (spam filtering there is unknown).
- Load: no test beyond unit/e2e. A hostel-wide reconnect storm is the
  realistic worst case; the hub drops slow clients by design.
