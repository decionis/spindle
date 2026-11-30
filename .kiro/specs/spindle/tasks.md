# Spindle tasks

Source of truth: `docs/briefs/brief.implement.md`. Each task names its requirements (`requirements.md`) and the proof that closes it. `[x]` means the proof exists in the repository today (v0.11.0, 23 November 2026); `[ ]` means it does not. Tasks done under the earlier specs keep their original IDs in brackets, for example `[T12]`, so `docs/evidence/kiro-run.md` still matches.

Rules for every task: follow `.kiro/steering/workflow.md` (test first, show the failing run, run the boundary checks, report). Do not tick a box without its proof.

## P0 — Design baseline

- [x] 0.1 Briefs, design source, brand tokens, mockups, diagrams and plan exist and match the palette. Req 24 · Proof: `docs/briefs/brief.*.md`, `docs/briefs/brief.design.pdf`, `assets/`.
- [x] 0.2 Implementation status separates planning from working code. Req 24 · Proof: `docs/implementation-status.md`.

## P1 — Protocol foundation

- [x] 1.1 IRCv3 client: CAP, SASL PLAIN, tags, `msgid`, backoff. Req 1 · Proof: `internal/wire` tests, interop run.
- [x] 1.2 NNTP client: AUTHINFO, POST, OVER, ARTICLE, UTF-8 MIME, dot-stuffing. Req 2 · Proof: `internal/wire` round-trip tests.
- [x] 1.3 Verified TLS for non-loopback links; plaintext refused. Req 3.1-3.2 · Proof: `internal/wire` tests.
- [x] 1.4 Transport errors name transport, cause and setting, with no credential [R10, Kiro session]. Req 3.3-3.4 · Proof: `internal/wire/transport_errors_test.go`.
- [x] 1.5 SQLite store with migrations; cache survives restart. Req 4.1-4.2 · Proof: `internal/store` tests, `TestLegacyMigrationAndSQLiteSettings`.
- [x] 1.6 `spindle migrate --data DIR`. Req 4.3 · Proof: `cmd/spindle` and `internal/store` schema tests.
- [x] 1.7 Independent Ergo 2.19.1 and INN2 2.7.1 round trip. Req 1.5, 2.4, 18.2 · Proof: `scripts/test-interop.sh` in the `interoperability` CI job.

## P2 — Decisions and durable replies

- [x] 2.1 Select 1-12 sources; human title and body; immutable source snapshots. Req 5 · Proof: `integration_tests/journey_test.go`.
- [x] 2.2 Operation ID and payload hash persisted before POST; Message-ID from operation ID. Req 6.1 · Proof: `internal/workspace/outbox_test.go`.
- [x] 2.3 Five retries give one decision; conflicting payload fails. Req 6.3-6.4 · Proof: journey tests.
- [x] 2.4 Uncertain POST verified before repost; conflicting stored content not acknowledged [R9]. Req 6.5-6.7 · Proof: `TestLostACKIsVerifiedAfterRestartWithoutReposting`, `TestConflictingArchiveContentIsNotAcknowledged`.
- [x] 2.5 Archive result and IRC announcement reported separately. Req 6.8 · Proof: workspace tests.
- [x] 2.6 Replies keep References; replayed update gives one reply; orphan replies shown. Req 7 · Proof: journey and Telegram tests.
- [x] 2.7 Restart recovery, Markdown export, `spindle recover`. Req 8 · Proof: `integration_tests/recovery_test.go`, export tests.
- [x] 2.8 Evidence: a Kiro correctness session on P2 code with a concrete finding and fix. Req 24.1 · Proof: Kiro session 44 (PR #74). Finding: a title that looks like an RFC 2047 encoded word came back decoded from the archive, so a correctly stored decision could fail as a conflict after a lost acknowledgement; fixed in `internal/wire` `encodeSubject`, proved by `TestDecisionBodyWithProtocolLookalikesIsStoredExactly`.

- [ ] 2.9 A reply may answer another reply (owner decided, 24 November 2026). `References` lists the root first and the direct parent last; the TUI can answer a selected reply. Req 7.1 · Proof: workspace, web, domain and TUI tests and an independent NNTP read (Kiro session 52, PR #84). Still open: the browser can show and send `parent` (task 2.10).

- [ ] 2.10 Browser: show which reply a nested reply answers, and let the user answer a specific reply, using `parent` from `/api/state` and `POST /api/replies`. Needs PR #82 (no innerHTML) and PR #84. Req 7.1, 10 · Proof: a browser spec at 390 and 1280 px, with axe.

## P3 — Terminal and browser

- [x] 3.1 TUI modes, panes, selection count, separate IRC/NNTP status, NO_COLOR and ASCII. Req 9.1-9.5 · Proof: `internal/tui` tests, `scripts/test-terminal.py`.
- [x] 3.2 Drafts: kept on Esc, shared across `demo --tui` and `tui`, editable while offline [U01, U02, U07]. Req 9.6-9.7 · Proof: `internal/tui` draft tests.
- [x] 3.3 Live search with position and count [U04]; editing keys [U05]. Req 9.8-9.9 · Proof: `internal/tui` tests (Kiro sessions 27, 28).
- [x] 3.4 One name per action; complete `?` guide [U09]; Sources view [U10]; visual fixes [U11]; live pane height [U13]; own messages not unread [U03]. Req 9.10-9.11, 21 · Proof: `internal/tui` tests, `docs/briefs/works.ux-review.md`.
- [x] 3.5 Browser workspace and website from shared tokens; dialogs with focus return; four widths; 44 px targets; axe. Req 10 · Proof: `integration_tests/browser/*.spec.mjs`.
- [x] 3.6 Loading, empty, offline, failed, saved, retry states; no-gateway hint. Req 11 · Proof: browser specs, `internal/tui/nogateway_test.go`.
- [x] 3.7 CLI help and errors [U12]; terminal-required message. Req 21.5-21.6 · Proof: `cmd/spindle/main_test.go`, `needterminal_test.go`.
- [x] 3.10 Replace the older templated `innerHTML` in `app.js`, `media.js` and `telegram.js` with `createElement`/`textContent`. Req 10 · Proof: the guard test in `accessibility.spec.mjs` finds no `innerHTML`, `outerHTML` or `insertAdjacentHTML` in `/static/*.js`; full browser suite 68/68 (Kiro session 51, PR #82).
- [ ] 3.8 Evidence: a walkthrough by someone who did not build Spindle. Req 19.4 · Proof: dated record in `docs/evidence/`. Owner task.
- [ ] 3.9 Evidence: a manual screen-reader pass of the browser workspace. Req 19.4 · Proof: dated record with reader and browser versions. Owner task.

## P4 — One real mobile handoff

- [x] 4.1 Handoff review shows thread and destination; no idle relay; labelled simulator. Req 12.1-12.2, 12.7 · Proof: workspace handoff tests, browser specs.
- [x] 4.2 Telegram pairing, allowlist, dedup, wrong-thread and revocation handling. Req 12.3-12.6 · Proof: `TestTelegramPairDeliverRouteReplayRestartAndRevoke`; observed on Telegram Desktop.
- [x] 4.3 Hosted owner sign-in, one-use device links, expiry, rate limit and lockout. Req 13 · Proof: `internal/access` and `integration_tests/browser/hosted.spec.mjs`.
- [ ] 4.4 Evidence: a physical-phone round trip with sanitized provider receipts. Req 12.4, 19.4 · Proof: dated record in `docs/evidence/`. Owner task.
- [x] 4.5 Decide webhook or long polling for the hosted Telegram path and record the choice. Req 12.3 · Proof: "Telegram transport when hosted" in `design.md` §7: keep long polling (Kiro session 41, PR #71).

## P5 — Optional media and terminal sharing

- [x] 5.1 Bounded image attachments, hash and alt text in NNTP, text fallback. Req 14 · Proof: `integration_tests/media_test.go`.
- [x] 5.2 Stalled uploads never block chat or saving [R14]. Req 14.4, 20.3 · Proof: `TestStalledImageUploadsDoNotBlockChatOrDecisions`.
- [x] 5.3 Emulator, cast format, fuzz target [T1-T3c]. Req 15.7 · Proof: `internal/termshare/screen`, `cast` tests, `FuzzScreenWrite`.
- [x] 5.4 `spindle record` with indicator and limits; secret scan; private storage [T4-T6]. Req 15.1-15.6 · Proof: `internal/termshare/record`, `scan` tests.
- [x] 5.5 Upload and frames routes; `spindle play`; TUI and browser attach and player [T7-T10]. Req 15.6-15.9 · Proof: `cmd/spindle` play tests, `integration_tests/browser/recordings.spec.mjs`.
- [x] 5.6 Human review of a sanitized recording [T11]. Req 15 · Proof: `docs/evidence/kiro-run.md`.
- [x] 5.7 Live share hub, one-use viewer links, `spindle share`, viewer page [T12-T16]. Req 16.1-16.6 · Proof: `internal/termshare/hub`, `internal/web/share_test.go`, `watch.spec.mjs`, `smoke-share.sh`.
- [x] 5.8 One wording per stop reason, restart notice, remove a viewer, Live share panel, test link lifetime [T17-T21]. Req 16.6-16.8 · Proof: `share_restart_test.go`, `share_viewers_test.go`, `share-panel.spec.mjs`.
- [x] 5.9 Recording and sharing on Windows through ConPTY. Req 15.10 · Proof: the `windows` job in `test.yml` passed on PR #75 (run 45273746898), including `TestShortCommandsOutputIsRecordedThroughConPTY` and the Ctrl+] record and share tests (Kiro session 45 and repair 1).
- [x] 5.10 Recording player on the phone page. Req 15.8, 12 · Proof: `TestDeviceSessionPlaysOnlyTheHandedOffThreadsRecording` and `phone-recording.spec.mjs` (Kiro session 46, PR #77).

## Data control

- [x] 6.1 Remove and restore a decision [R17]. Req 17.1-17.3 · Proof: `integration_tests/browser/workspace-data.spec.mjs`, workspace tests.
- [x] 6.2 Chat retention setting [R18]. Req 17.4 · Proof: `internal/workspace/retention_test.go`.

## P6 — Validation and performance

- [x] 7.1 Independent NNTP reader reads the archive. Req 18.2 · Proof: `integration_tests/independent_test.go`.
- [x] 7.2 Loopback latency measured (cold start, send, resurrect) and the offline state shown on disconnect. Req 20.1 · Proof: `internal/measure` (`TestMeasure_ColdStart`, `SendLatency`, `ResurrectLatency`, `ReconnectRecovery`), `docs/implementation-status.md`.
- [x] 7.3 Archive scale with enforced budgets; full sync about linear [R12]. Req 20.2, 20.4 · Proof: `TestMeasure_ArchiveScale`, "Archive sync speed" in `docs/implementation-status.md`.
- [x] 7.4 Machine install time measured. Req 20.1 · Proof: `scripts/measure-install.sh`.
- [x] 7.5 Idle memory measured (22.2 MiB RSS, one run). Req 20.1 · Proof: `docs/gap-review-2.md`.
- [x] 7.6 Study materials: `--sample retry|cache`, transcripts, answer key. Req 19.2, 21.7 · Proof: `internal/lab/sample_test.go`, `cmd/spindle/sample_test.go`.
- [x] 7.7 Measure reconnect recovery time: from the server coming back to IRC and NNTP both online and a queued decision saved. Req 20.1 · Proof: `TestMeasure_ReconnectRecovery` (restarts each fixture on the same address), "Reconnect recovery" in `docs/implementation-status.md`: about 3.0 s in three runs, set by the 3 s refresh tick (Kiro session 37).
- [x] 7.8 Measure keyboard completion of the core task (key count and time) in the PTY journey. Req 20.1, 21.1 · Proof: `keyboard_completion` in the JSON report of `scripts/test-terminal.py`: 9 command keys and 117 typed characters at 80×24 and 120×36 in three runs (Kiro session 40, PR #70).
- [ ] 7.9 Three repeatable clean-data demos, recorded. Req 19.1 · Proof: dated record with revision and commands.
- [ ] 7.10 Dry run of the study with one uncounted person. Req 19.2 · Proof: notes and any wording changes in `docs/developer-study-plan.md`. Owner task.
- [ ] 7.11 The 3-5 person developer study, including first-install time for a person. Req 19.2-19.3, 19.5 · Proof: report in `docs/evidence/`. Owner task.
- [x] 7.12 Check that browser and terminal show the same identities for one decision. Req 19.6 · Proof: `TestBrowserAndTerminalShowTheSameDecisionIdentity` in `integration_tests/identity_test.go` (Kiro session 42, PR #72).
- [x] 7.13 Fix the test helpers that cancel `workspace.Open`'s context on return: `openWorkspace` in `internal/workspace/outbox_test.go` and `openTestServer` in `internal/web/server_test.go`. Req 18.1 · Proof: `TestQueuedDecisionIsPostedOnceByBackgroundLoop` and `TestHandler_QueuedResurrectIsSavedByBackgroundLoop` failed before the fix (pending=1 after 10 s) and pass after (Kiro session 38).
- [x] 7.14 Same helper fix for `openRecWorkspace` in `internal/web/recording_test.go`, `startGateway` in `cmd/spindle/testhelpers_test.go` and `startDemo` in `cmd/spindle/sample_test.go`, found in task 7.13. Req 18.1 · Proof: `TestRecordingWorkspaceQueuedDecisionIsPostedOnceByBackgroundLoop`, `TestGatewayQueuedDecisionIsPostedOnceByBackgroundLoop` and `TestDemoWorkspaceReconnectsIRCByBackgroundLoop` failed before the fix and pass after (Kiro session 39, PR #68).

## P7 — Distribution, hosting and judge materials

- [x] 8.1 GoReleaser for 3 OSes × 2 architectures; archives, deb, rpm, apk; cask and Scoop; checksums. Req 22.1-22.2 · Proof: `.goreleaser.yaml`, `packaging.yml` jobs, release v0.11.0.
- [x] 8.2 Install scripts with SHA-256 check for sh and PowerShell. Req 22.2 · Proof: `unix-install`, `windows-install` CI jobs.
- [x] 8.3 Release only from green `master`; published, not draft. Req 22.3 · Proof: `release.yml` `tag` job.
- [x] 8.4 `spindle version`, default data folder, `spindle demo` with no account. Req 22.4-22.6 · Proof: `cmd/spindle` tests, `firstrun_test.go`.
- [x] 8.5 Hosted stack and smoke tests. Req 23.1 · Proof: `deploy/judge`, `judge-stack` CI job.
- [x] 8.6 Azure infra, images, migrations, deploy, OIDC, data disk. Req 23.2-23.4 · Proof: `deploy.yml` run on `b78641c` succeeded; `https://spindle.decionis.com/api/health` answered 200 on 23 November 2026.
- [x] 8.7 Public repository with Apache-2.0 license and `.kiro/`. Req 24.3 · Proof: `LICENSE`, GitHub license API reports Apache-2.0.
- [ ] 8.8 Signed binaries for macOS and Windows. Req 22 · Proof: notarized cask and signed zip. Owner task (paid certificates).
- [ ] 8.9 winget manifest and publishing. Req 22.2 · Done so far: 0.11.0 manifest (session 43, PR #73) and the `winget.yml` pipeline (session 50, PR #81). Proof still needed: the owner adds `WINGET_TOKEN`, runs `gh workflow run winget.yml --ref master -f version=v0.12.0`, the upstream PR merges, and `winget install Decionis.Spindle` works.
- [ ] 8.10 The [2:30 narrated screen recording](../../../assets/demo/README.md) is ready. Publish it as Public on YouTube and add the watch URL to Devpost. Req 24.3 · [Submission fields](../../../docs/submission-readiness.md#fields-for-the-entrant).
- [ ] 8.11 Kiro writeup built only from `docs/evidence/kiro-run.md`. Req 24.1-24.2 · Proof: `docs/kiro-development.md` reviewed by the owner.
- [ ] 8.12 Entrant declarations, current rules and eligibility checked; submission sent. Req 24.5 · Proof: owner confirmation. Owner task.

## Order for the open tasks

1. 8.9 (Kiro prepares; the owner publishes).
2. Owner tasks: 3.8, 3.9, 4.4, 7.9-7.11, 8.8, 8.10-8.12.
