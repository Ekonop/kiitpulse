# KIITPulse — Play Store listing draft

Draft only. Nothing has been submitted. Branding note first: using the
"KIITPulse" name publicly is Vansh's decision (MIT covers the code, not
the KIIT name/logo) — if the name changes, this file changes with it.
Voice is described as a stage feature only if it ships enabled; if v1
ships with the voice gate off, delete the voice lines marked † before
submitting, because the listing must not promise what the build hides.

## Title (max 30 chars)

```
KIITPulse — Campus Radar
```
(24 chars)

## Short description (max 80 chars)

```
See what's surging in your campus zone right now. Ephemeral by design.
```
(71 chars)

## Full description (max 4000 chars)

```
KIITPulse is a hyper-local radar for KIIT campus. It shows what is
surging right now in the zone you are physically standing in — Campus
15, KSAC, KP Hostels, the food court — ranked by velocity, not by who
posted last.

HOW IT WORKS
• Your zone is your feed. Location is resolved on your phone to a
  campus zone; the server only ever learns the zone, never a location
  history.
• Topics rise by velocity: messages, reactions and voice joins† push a
  room up the radar, and quiet rooms decay and disappear on their own.
• Every topic is a room. Drop in, talk, react. Messages vanish 24
  hours after the last reply. There is no permanent feed and no
  follower graph to perform for.
• Voice stages† let a room talk out loud: listen freely, raise a hand,
  speak when a moderator grants the stage.

STUDENTS ONLY, VERIFIED
Sign-in is a one-time code emailed to your @kiit.ac.in mailbox. No
password, no public sign-up, no strangers. Your roll number labels your
messages, so rooms stay accountable without real-name exposure.

EPHEMERAL BY DESIGN
Rooms and messages expire. Activity counters behind your passport
badges delete themselves after 7 days away. We do not sell data, show
ads, or run third-party analytics or tracking SDKs.

SAFETY BUILT IN
Long-press any message to report it or block its sender. Messages
reported by three distinct students are hidden automatically, and
moderators review the report log. Delete your data any time from
Passport → Delete my data.

Made by a KIIT student, for the campus as it actually is: local,
fast-moving, and gone by tomorrow.
```

## Category / tags

- Category: Social (alternative: Communication)
- Tags: campus, community, chat, local
- Content rating questionnaire: user-generated content + user-to-user
  communication = expect Teen/Mature depending on answers; voice chat†
  must be declared if enabled. Target audience 18+ recommended (student
  body, UGC) — this also avoids Families-policy obligations.
- Contains ads: No. In-app purchases: No.

## Data Safety draft (mapped to actual data flows)

Answer from the code, not from vibes. "Collected" = transmitted off the
device. Re-check this table against the build you actually submit,
especially if voice is enabled.

| Play data type | Collected? | Shared? | Purpose | Retention / notes |
|---|---|---|---|---|
| Email address | Yes | No | Account management (OTP sign-in), app functionality | Roll-number email is the identity; no password stored. OTP codes stored only as keyed hashes, 10-min TTL. |
| User IDs | Yes | No | App functionality | Roll number labels messages/stage roster; derived from the verified email. |
| Precise location | No — processed on-device only | No | App functionality (zone resolution) | Coordinates never leave the phone; only the resolved campus zone is sent. Permission: ACCESS_FINE/COARSE_LOCATION, while-in-use. |
| Approximate location | Yes (campus zone) | No | App functionality | Zone presence set in Redis; removed on account deletion. Declare as collected, not shared, ephemeral processing where the form allows. |
| Messages (in-app) | Yes | No (visible to room members by design) | App functionality | Stored ≤24h after last reply, then deleted. |
| Audio / voice† | Only if voice enabled: relayed live via LiveKit, not recorded | No | App functionality | RECORD_AUDIO permission is in the manifest even with the gate off — consider removing it for a voice-off v1 build, or declare honestly. |
| App activity (messages sent, topics opened, stages joined, zones visited) | Yes | No | App functionality (passport badges) | Counters expire after 7 days of inactivity. |
| Reports / block lists | Yes | No | Safety/moderation | Reports kept 30 days for moderators; blocks until removed/deleted. |
| Device or other IDs | No | — | — | No analytics/ads SDKs, no advertising ID. |
| Crash logs / diagnostics | No | — | — | No crash-reporting SDK in the build. (Server logs hold IPs/timestamps operationally — if Play's form or your privacy policy needs it, say so there.) |

Security practices answers: data encrypted in transit (HTTPS/WSS) —
only true once the production deployment exists; do not tick it for a
build pointing at a dev server. Users can request deletion: Yes
(in-app + web URL below).

## Privacy policy + account deletion URLs

Play requires both as public URLs, not repo files.

- Host `PRIVACY.md` rendered as HTML on the deployment domain (or
  GitHub Pages) — e.g. `https://<domain>/privacy`. Update the "Contact"
  line with a real developer email first; "see the listing" is circular.
- Account deletion URL: a page (can be a section of the privacy page
  with its own anchor/URL, e.g. `https://<domain>/delete-account`)
  explaining in-app deletion (Passport → Delete my data) and the web
  path (email the developer from your @kiit.ac.in address with your
  roll number). Play requires the web path to work without reinstalling
  the app — someone must actually read that mailbox.
- The same URLs go in the listing and, for privacy, ideally in-app.

## App access (reviewer notes draft)

```
All content requires sign-in with a @kiit.ac.in student email and a
one-time code. For review we have enabled a reviewer identity:
  Email: <KIITPULSE_REVIEWER_EMAIL value>
  Code:  <KIITPULSE_REVIEWER_OTP value>
Enter the email, accept the community rules, tap "Email me a code"
(no mail is sent to the reviewer address), then enter the code above.
Location permission can be denied; the radar then asks you to pick a
zone manually. Voice stages are <enabled / disabled in this build>.
```

Only paste real values into Play Console, never into this repo. Unset
the reviewer env vars after review (docs/DEPLOY.md).

## Screenshot shot-list (phone, min 2, aim 5–6)

Retake on a physical device against the live backend with seeded,
presentable rooms (no real students' messages). Existing `screenshots/`
are a starting point only.

1. Gate screen — "students only" OTP sign-in.
2. Radar, Campus 15 — surging topics with velocity badges.
3. Topic room — chat with reactions, ephemeral banner.
4. Voice stage† — speakers + hand-raise (only if voice ships enabled).
5. Passport — foil badges + Delete my data visible.
6. Report/block sheet — long-press menu (safety story).

Also needed: 512×512 icon (done: `apps/mobile/store/play-icon-512.png`),
1024×500 feature graphic (not done), optional promo video (skip v1).

## Release checklist pointer

Keystore, Play Console account, closed test (12 testers / 14 days),
declarations and build commands: `docs/PLAY_STORE.md`.
Deployment: `docs/DEPLOY.md`.
