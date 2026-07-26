# Changelog

All notable changes to Claudeometer are documented here.
This project adheres to [Semantic Versioning](https://semver.org).

## [0.7.1] — 2026-07-26

### Fixed
- **Only one copy runs at a time.** Nothing stopped several instances, and each one
  polls `/api/oauth/usage` on its own timer plus once immediately at launch — so N
  copies meant N times the request rate against an endpoint that rate-limits,
  ending in a "Claude is busy" banner for everyone. Duplicates were also easy to
  miss, since the process is named `ClaudeUsageBar`, not `Claudeometer`, and
  survived the obvious `pkill`. A launch-time check now exits immediately if an
  earlier instance is live, before any status item or fetch exists. Simultaneous
  launches resolve deterministically (earlier launch date wins, PID breaks ties),
  so two copies can never both decide to quit.
- **A rate-limited cold start no longer blanks the panel.** `snapshot` was only
  ever set by a successful fetch, so a launch that ran straight into an HTTP 429
  showed "Waiting for data" and no numbers at all for the full ten-minute backoff.
  The last successful reading is now cached to disk and shown while the first fetch
  is in flight, with the menu-bar tint muted and a banner dating it ("showing usage
  from 37m ago") so it can't be mistaken for live. Readings older than the 5-hour
  window are discarded rather than shown, since that window has almost certainly
  rolled over. The cache holds no credentials — only what the usage endpoint
  already returned.

### Changed
- `UsageSnapshot`, `UsageResponse`, `UsageWindow`, and `ExtraUsage` moved to
  `ClaudeUsageBarCore` alongside the new cache, so the freshness rules are
  unit-testable without launching a menu-bar app.

## [0.7.0] — 2026-07-26

Needs the relay at **0.5.0 or later** (deployed). Older clients keep working
against it; they just don't publish a weekly reset until they update.

### Added
- **One account can back several borrowers at once.** The relay allowed a lender
  exactly one active borrower, rejecting the second with HTTP 409 "lender is
  currently lending". A lender may now approve as many concurrent borrows as they
  choose — each approval seals their credential separately to that requester's
  key, so concurrent borrowers share no state and simply spend the same quota.
  Requires the relay at 0.4.0 or later.
- **Teammates' weekly usage and weekly reset are visible.** Team rows only ever
  showed the 5-hour window, so the window that usually decides whether someone can
  lend was invisible. Each row now carries a second caption line with the weekly
  percentage and when it rolls over, and both lines name their window (`5h resets
  in 1h 52m · 3m ago` / `7d 38% · resets Thu 03:29`) — previously a bare "resets
  in 1h 52m" gave no clue which window it meant.

  The weekly percentage already crossed the relay, but the weekly *reset* did not:
  `POST /usage` carried a single `resetAt` (the 5-hour one). Added
  `sevenDayResetAt` to the usage post, the `usage_posts` table, and `GET /board`.
  Requires the relay at 0.5.0 or later; rows from older clients show the weekly
  percentage without a reset rather than implying the week never rolls over.

### Changed
- **Anyone may ask anyone.** Eligibility compared your usable capacity against
  the lender's and hid the button unless theirs beat yours by 10 points — so a
  teammate at 90% was unaskable when you sat at 30%, even though it is *their*
  remaining quota a borrow spends, not yours. Your own usage is no longer an
  input: a lender is askable whenever they still have headroom on both windows.
  The weekly-limit gate is unchanged, since capacity still weighs both windows.

### Fixed
- **The panel no longer jumps to the other side of the screen.** The menu-bar
  shimmer redraws at 12fps and each frame reassigned `NSStatusItem.length`,
  relaying out the whole menu bar — which moved the button the popover was
  anchored to, leaving AppKit to re-anchor against a stale rect. The width is now
  written only when it actually changes, and never while the panel is open.
- **The panel scrolls instead of clipping.** Content was capped at 760pt with no
  way to reach the overflow, so a large team pushed the footer's refresh and ⋯
  controls off the bottom. Page content now scrolls with the footer pinned,
  bounded by what the screen can show, and the scroll position survives the
  background refresh.
- **Inactive teammates are no longer askable.** "Request 2h" appeared on rows
  whose usage was two days stale. A borrow needs the lender's app running to
  approve it and seal the credential, so only teammates currently online are
  offered.
- **Accounts can no longer be swapped.** Two teammates could end up borrowing
  from each other simultaneously, each spending the other's quota for no net
  gain and neither able to end their own borrow. Refused now on both sides: the
  request button is withheld, the lender sees why instead of an Approve button,
  and the relay rejects it at request and approve time.

## [0.6.0] — 2026-07-10

### Added
- **Weekly reset time.** The "This week" section now shows when the weekly
  windows roll over, matching the 5-hour gauge's `resets …` caption.

### Fixed
- **Borrowing weighs the weekly limit.** Eligibility compared only the 5-hour
  window, so a teammate whose 5-hour window had just reset looked like a good
  lender even with their weekly quota nearly spent — borrowing them hit the
  weekly limit immediately. A borrow now spends the *lender's* quota on both
  windows, so lenders are ranked by usable capacity (`min` of the two windows'
  headroom) and must beat your own by a worthwhile margin. A lender whose
  5-hour window rolls over during the borrow is valued at its full allowance;
  your own imminent reset likewise suppresses a pointless borrow.
  `availableToLend` now requires headroom on both windows.
- **Lending while borrowing leaked a third party's credentials.** Approving an
  incoming request read the *live* Claude Code keychain item, which holds
  someone else's blob while you are borrowing — so the requester received that
  person's Claude login without their consent. Approval now always seals your
  own account's credential.
- **Borrow buttons the relay would reject are no longer shown.** "Request 2h"
  was offered while you already held an active borrow, and on teammates already
  lending to someone else; both cases were rejected server-side with HTTP 409.

## [0.5.0] — 2026-07-09

### Changed
- Version-bump release with no functional changes — cut to verify the new
  in-repo Homebrew tap (`Casks/` in this repo) delivers upgrades end-to-end.

## [0.3.0] — 2026-07-08

### Added
- **Multiple teams.** Create, join, and leave more than one team from a new
  drill-in Teams hub (team list → per-team board). Team names are globally
  unique, owners approve join requests, and usage sharing + borrowing are
  scoped to each team — what you share with one team is redacted from others.
- **Team-board presence.** Boards now show who's online and how fresh each
  teammate's usage is, sorted online-first.

### Changed
- Borrowing is enforced within shared teams: one active borrow at a time, and
  at most one pending request per lender.

## [0.2.4] — 2026-07-02

### Added
- **Borrow-flow notifications.** The borrower is alerted when a request is
  approved, declined, about to end (~10 min), or has ended; the lender's request
  notification gains **Approve / Reject** actions; and the lender is told when a
  borrowed account is returned — alongside the existing usage-threshold alerts.

### Changed
- Proper reverse-DNS bundle identifier (`com.sgsi.claudeometer`) + ad-hoc
  code-signing, so the app has a consistent, registrable identity.

### Known limitation
- macOS **blocks notification delivery for unsigned / ad-hoc builds**
  (`UNErrorDomain 1` — "Notifications are not allowed for this application"). The
  notification code above is complete but stays **dormant until the app ships
  Developer ID-signed + notarized** (planned). The identifier change may also
  re-prompt once for Keychain + notification permission after upgrading.

## [0.2.3] — 2026-07-02

### Changed
- **Borrow eligibility is now relative.** A teammate's "Request" button appears only
  when *your* 5-hour usage is higher than theirs — you borrow from whoever is less
  depleted than you — replacing the fixed "under 50%" rule. The "N lendable" count
  follows the same logic.

## [0.2.2] — 2026-07-02

### Changed
- **Polished popover UI** — serif usage gauge, gradient bars, teammate avatars,
  pill tags, and a warm cream/terra palette matching the landing-page mockups.

### Fixed
- **Borrowing is now clearly shown.** While on a teammate's account, the popover
  shows the *borrowed* account's usage with an **"on <name>'s quota · time left"**
  banner, and that teammate's board row shows **"Borrowing · time left"** instead of
  offering another "Request".
- **Board attribution.** Your board entry always reports your *own* account (even
  while borrowing), and ending a borrow (switch back / auto-revert) now **revokes it
  on the relay** — so the "borrowing from…" tag clears instead of lingering the full
  window.
- **Menu-bar badge %** refreshes on every poll during the 90–100% blink (it was
  frozen at the value from when it crossed 90%, disagreeing with the popover).
- **No more duplicate "… (borrowed)" accounts** — borrowed logins are ephemeral
  (removed on revert) and no longer appear in the ••• menu as reusable.

## [0.2.1] — 2026-07-02

### Fixed
- **Board attribution while borrowing.** When you're on a teammate's borrowed
  account, the app now reports your **own** account's usage (not the lent one), and
  the board shows who is **borrowing from / lending to** whom — so a borrower is no
  longer mistaken for a heavy user of their own quota.

### Added
- **In-app team setup.** The app **prompts for the relay URL on first launch**
  (skippable) and adds a **"Set team relay URL…"** item to the ••• menu — both apply
  immediately, with no config files or relaunch. Install via Homebrew and configure
  entirely in-app.
- Active-borrow tags ("borrowing from…", "lending to…") on the Team page.

## [0.2.0] — 2026-07-02 — Team mode

Claudeometer grows from a personal usage meter into an opt-in **team account-pooling** tool.

### Added
- **Team usage board** — enroll with just a name and see every teammate's live 5-hour
  usage and when their window renews, so you know who has headroom before you're stuck.
- **Borrow a teammate's quota** — request a fixed window (default 2h); they approve from
  their menu bar and your Claude Code switches to their account, then **auto-reverts** when
  the window ends.
- **End-to-end encrypted transfer** — a lent credential is sealed (X25519 ECIES) directly to
  the borrower; the self-hosted relay only ever carries opaque ciphertext and never sees a token.
- **Local multi-account switch** — vault several Claude logins and one-click switch which one
  Claude Code uses, with a time-boxed auto-revert and a borrowed badge in the menu bar.
- **Two-page popover** — a compact personal page plus a separate **Team** page.
- **Self-hosted relay** (`relay/`) — a small Go + SQLite service with Ed25519-signed requests
  and a zero-knowledge mailbox; see `relay/PROTOCOL.md`.

### Notes
- Team mode is **opt-in and off by default**. The relay URL is configured locally
  (`CLAUDEOMETER_RELAY_URL` env or `~/Library/Application Support/Claudeometer/relay-url`) and
  is never hardcoded in the repo — with none set, Claudeometer stays a personal, offline meter.
- Credentials never touch disk in plaintext — they live only in the macOS Keychain.

## [0.1.0] — 2026-06-29 — Initial release

- Native macOS menu-bar meter for your Claude usage: the live 5-hour window with a
  green→red gradient and a mood emoji.
- Popover with burn rate + ETA, 7-day / Sonnet / Opus / OAuth-apps quotas, a 24h pace
  sparkline (30-day local history), and "Hot sessions" from your local Claude Code logs.
- Graduated notifications at 50 / 75 / 90 / 100% of the 5-hour window.
- Reads the Claude Code OAuth token from the macOS Keychain; everything stays on your Mac,
  no telemetry.

[0.2.4]: https://github.com/SGSI/claudeometer/releases/tag/v0.2.4
[0.2.3]: https://github.com/SGSI/claudeometer/releases/tag/v0.2.3
[0.2.2]: https://github.com/SGSI/claudeometer/releases/tag/v0.2.2
[0.2.1]: https://github.com/SGSI/claudeometer/releases/tag/v0.2.1
[0.2.0]: https://github.com/SGSI/claudeometer/releases/tag/v0.2.0
[0.1.0]: https://github.com/SGSI/claudeometer/releases/tag/v0.1.0
