# Feature design

Use brief.design.md D04-D09 and D14 as the source of truth, plus docs/starter/protocol-contracts.md. Do not duplicate and gradually diverge from that design here.

One personal gateway owns an IRC identity, NNTP access, SQLite cache/outbox, and paired phone mapping. Thin TUI/web clients render confirmed and pending states. A stable operation namespace links source messages to an NNTP article; References link replies. Provider receipts are mapped explicitly. Separate delivery records track NNTP posts, IRC announcements, and mobile sends.

The local fixture is for reproducibility. Acceptance also requires independently implemented protocol servers and an independent NNTP reader. Prepared assets and mockups do not satisfy that proof.

Correctness properties to exercise in a real Kiro session: stable effect under replay, payload conflicts, uncertain acknowledgement recovery, Unicode/MIME round trip, missing parents, and revoked mobile mappings. Record the actual session result in docs/implementation-status.md.

## Correctness properties and their proofs

Each row names the test that proves the property. A row marked "open" has no passing proof yet.

| Property | Requirement | Proof |
| --- | --- | --- |
| Five retries give one article | R2, R3 | `TestResurrect_FiveRetriesOneArticle` in `internal/workspace/outbox_test.go` |
| Changed payload under one key conflicts | R3 | `TestResurrect_PayloadConflict`, `TestReserve_Conflict`, `TestHandler_ResurrectConflict409` |
| Lost acknowledgement is verified before repost | R9 | `TestLostACKIsVerifiedAfterRestartWithoutReposting` in `integration_tests/journey_test.go` |
| Different stored content is never acknowledged | R9 | `TestConflictingArchiveContentIsNotAcknowledged` |
| Unicode and MIME survive NNTP | R1 | `TestNNTP_ArticleRoundTrip`, `TestEncodeDecodeArticle_RoundTrip` in `internal/wire/roundtrip_test.go` |
| Missing parent stays visible | R4 | `TestArchiveBeyond512IncrementalRestartAndMissingRootReconciliation`, `TestSavedSourcesAndMissingParentHaveTextCues` |
| Phone reply replay gives one reply | R4, R15 | `TestPhoneReply_Deduplicated`, `TestHandoff_DuplicateReplyDeduped`, `TestPairExpiryReplayRateLimitAndSecretRedaction` |
| Revoked mapping stops delivery | R6, R11, R15 | `TestHandoff_RevokeStopsDeliveries`, `TestTelegramPairDeliverRouteReplayRestartAndRevoke`, `TestSessionRestartRevocationRotationAndNoPlaintextSecrets` |
| Secrets stay out of errors | R10 | `TestAuthenticationRejectionDoesNotExposeSecrets` |
| Errors name transport, cause and setting | R10 | `TestTLSFailureNamesTransportCauseAndSetting`, `TestAuthenticationRejectionNamesTransportAndSetting` in `internal/wire/transport_errors_test.go` (written by Kiro CLI) |
| Bad certificates are rejected | R10 | `TestTLSRejectsUntrustedWrongHostAndExpiredCertificates` |
| Attachment envelope and bounds | R13 | `internal/media/service_test.go`, `internal/store/identity_test.go` |
| Render workers stay bounded | R14 | `TestTwoWorkersStayBoundedAfterDeadlineAndCancellation` |
| Chat and saving stay responsive during stalled uploads; each upload ends by itself | R14 | `TestStalledImageUploadsDoNotBlockChatOrDecisions` in `internal/web/media_stall_test.go` |
| Archive scale within limits; background catch-up | R12 | `TestMeasure_ArchiveScale` in `internal/measure/scale_test.go`: first page and restart under 1 s, background sync under 60 s, heap under 64 MiB at 5,000 articles |
| Telegram duplicate, unrelated chat and wrong thread make no article | R15 | `TestTelegramPairDeliverRouteReplayRestartAndRevoke` (chat 99 update, second handoff stays empty, replay) |
| Hosted device denied after expiry or revocation | R11 | `TestDevicePairingIsAtomicSingleUseAndExpires`, `TestSessionRestartRevocationRotationAndNoPlaintextSecrets` |
| Clean-install machine time measured | R16 | `scripts/measure-install.sh`; CI runs it per platform in `.github/workflows/packaging.yml` |
| Clean-install time for a person observed | R16 | open: needs an observed session |
| Removed decision hidden everywhere, survives restart and rescan, NNTP untouched | R17 | `TestForgetHidesThreadEverywhereButLeavesNNTP`, `TestForgetRestoreAndRetentionRoutes`, `TestForgetNeedsConfirmationAndSaysWhatRemains`, `workspace-data.spec.mjs` |
| Retention never removes a used source; legacy rows use message time | R18 | `TestSourceRetentionKeepsDecisionSources`, `TestPurgeSourcesUsesMessageTimeForLegacyRowsAndKeepsUsedIDs` |

Record each Kiro session result in `docs/evidence/kiro-run.md`. Do not record a result there that Kiro did not produce.
