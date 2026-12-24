# KIITPulse — Play Store launch checklist

State after `feat/complete-mvp`: OTP-verified sign-in, report/block with
auto-hide, account deletion, release signing template, targetSdk 35, real
launcher/adaptive icon, cleartext off (loopback only), privacy policy draft
(`PRIVACY.md`), store icon at `apps/mobile/store/play-icon-512.png`.

## Needs Vansh / external setup

1. **Backend hosting (HTTPS + WSS).** Deployment package is ready
   (`infra/docker-compose.prod.yml` + Caddy + `docs/DEPLOY.md` runbook,
   hosting options compared there) but nothing is deployed. The app must
   point at a public backend: build with `--dart-define=PULSE_BACKEND=live
   --dart-define=PULSE_API_URL=https://<host>`. Needs a domain, Redis, a
   >=32-byte `KIITPULSE_JWT_SECRET`, SMTP for OTP codes
   (`KIITPULSE_SMTP_*`), moderator rolls (`KIITPULSE_MODERATOR_ROLLS`),
   and LiveKit only if voice is enabled (real keys, not `--dev`; voice is
   gated by `KIITPULSE_VOICE_ENABLED=1` and off by default). Never set
   `KIITPULSE_AUTH_DEV_MODE` in prod.
2. **Upload keystore.** Generate per `apps/mobile/android/key.properties.example`,
   back it up, enable Play App Signing. Losing it is recoverable via Play
   support but painful.
3. **Play Console** ($25 one-time): identity verification, then for a new
   personal account a **closed test with 12+ testers opted in for 14
   continuous days** before production access.
4. **Listing assets:** draft in `docs/STORE_LISTING.md` (title, short/full
   description, Data Safety mapping, screenshot shot-list, reviewer
   notes). 512 icon done; still needed: 1024x500 feature graphic, 2+
   phone screenshots retaken on device. Note the README caveat: MIT
   covers the code, not the KIIT name/logo — using "KIITPulse" publicly
   is a branding decision.
5. **Declarations:** Data Safety (email, precise location in-app only,
   messages 24h, no ads/analytics), content rating (UGC + voice chat),
   target audience 18+ recommended, account-deletion URL (host PRIVACY.md
   and point to its deletion section), privacy policy URL.
6. **Reviewer access:** implemented. Play reviewers cannot receive a
   @kiit.ac.in OTP, so the backend has an env-gated reviewer identity
   (`KIITPULSE_REVIEWER_EMAIL` + `KIITPULSE_REVIEWER_OTP`, off by default,
   rate-limited, audit-logged). Set both only during review, paste them
   into App Access notes (draft in `docs/STORE_LISTING.md`), unset after.
   Never add the reviewer roll to `KIITPULSE_MODERATOR_ROLLS`.
7. **Moderation ops:** someone must read the report log
   (`kiit:mod:reportlog` in Redis, 30-day TTL) and act. Auto-hide at 3
   reports is a floor, not a moderation team.
8. **On-device test:** location permission flow, mock-GPS flag, voice audio
   (signalling is verified; audio has never been heard on a phone).

## Build

```bash
cd apps/mobile
flutter build appbundle --release \
  --dart-define=PULSE_BACKEND=live \
  --dart-define=PULSE_API_URL=https://<your-host>
# verify targetSdk 35 + signing in the bundle before upload
```
