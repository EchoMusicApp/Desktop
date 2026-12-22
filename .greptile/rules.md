# Echo Music Desktop — Greptile Review Rules

## Project context
Echo Music Desktop is the Go desktop client for Echo Music (GPL-3.0), maintained by Aditya Yadav (iad1tya), built on/forked from Meiro. Sister repo: EchoMusicApp/Echo-Music (Kotlin/Android). Key clusters: Echo Connect (mDNS/pairing/local HTTP JSON API sync with the Android app) and login/sign-out reliability. Features already ship even if docs don't mention them (Last.fm scrobbling with offline outbox, extensions, lossless audio add-ons) — never claim a feature is missing without checking the code.

## Hard rules — flag as high severity
1. **Brand identity untouchable**: no changes to name, logo/icon, colours, visual language, tone, README presentation without maintainer approval. Flag any rebrand/redesign/rename.
2. **Distribution/monetisation untouchable**: manual website updates with ads are the maintainer's only earning route. Flag any change/recommendation against OTA/ad distribution.
3. **No secrets**: flag committed API keys, tokens, cookies, credentials, signing keys.
4. **Licence**: GPL-3.0, upstream Meiro notices preserved. Flag code copied from AGPL or non-GPL-compatible sources; prefer clean-room implementations.
5. **No legal/IP statements** in code, comments or docs.

## High-risk areas — extra scrutiny, maintainer decision required
- Playback engine / stream resolution
- Auth / YouTube account sign-in / cookies / session persistence
- Echo Connect protocol, pairing, LAN HTTP API surface
- Downloads / offline / DRM-adjacent code
- Architecture changes, large refactors, new dependencies with broad scope
Flag these clearly; do not approve them as low-risk.

## Review standards
- Prefer small, scoped diffs. Flag unrelated changes bundled into a PR.
- New logic needs tests where the repo has tests for that area; bug fixes should include a regression test when feasible.
- CI must be green. Flag PRs with failing/missing CI, merge conflicts, or dirty branches.
- Go: flag unchecked errors, goroutine leaks, missing context cancellation/timeouts on network calls, data races / unsynchronised shared state, blocking the UI thread, and hardcoded user-facing strings where i18n exists.
- Playback/login: flag missing error handling and silent failure paths — recover before surfacing errors; flag session/sign-out regressions.
- Performance: flag polling where presence/change-driven sync exists (Echo Connect), unnecessary allocations in hot paths, startup-path regressions.
- Docs/translations/dependency patch-minor: low risk if diff is clean and CI green.
- Themes/UI features: large visual additions are maintainer decisions, not auto-mergeable.

## Comment style
Short, specific, human maintainer tone. Name exact file/line/behaviour and the fix. No boilerplate, no praise padding, no fix-date/feature promises. Quick verdict on junk/spam PRs.
