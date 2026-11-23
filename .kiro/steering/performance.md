---
inclusion: fileMatch
fileMatchPattern: "{internal/workspace/**,internal/wire/**,internal/store/**,internal/lab/**,internal/measure/**,internal/media/**,internal/termshare/hub/**,internal/web/**}"
---

# Performance

Targets are not results. Record every number with the machine, OS, Go version, data size, method and the number of runs. Say "one run" when it was one run.

## Budgets enforced by tests

| Measure | Limit | Test |
| --- | --- | --- |
| Archive first page | 1 s | `TestMeasure_ArchiveScale` |
| Restart from cache | 1 s | `TestMeasure_ArchiveScale` |
| Background archive catch-up | 60 s | `TestMeasure_ArchiveScale` |
| Go heap after GC during scale test | 64 MiB | `TestMeasure_ArchiveScale` |
| Chat and saving during stalled image uploads | answer within 1 s | `TestStalledImageUploadsDoNotBlockChatOrDecisions` |
| Share stop reaches every viewer | 1 s | `internal/termshare/hub` tests |

A change that breaks a budget is a regression. Do not raise a limit to make a test pass; find the cause.

## Last measured (one run each, macOS arm64, loopback)

| Measure | Value | Source |
| --- | --- | --- |
| Demo ready to serve | 0.16 s | `docs/product-review.md` |
| Idle demo peak memory (RSS) | 22.2 MiB | `docs/gap-review-2.md` |
| Archive sync, 10,000 articles | 1.5 s manual, 3.3 s background | `docs/implementation-status.md` |
| Installed binary to first decision | 0.5 s | `scripts/measure-install.sh` |
| Binary size | 19 MB | `docs/product-review.md` |
| Reconnect recovery (IRC, NNTP, queued decision saved) | about 3.0 s each, three runs | `docs/implementation-status.md` |

## Rules

- Each archive refresh reads one bounded page (`wire.ArchivePageSize`) and releases the operation lock between pages.
- Never copy a whole collection per request. Shared slices are replaced, never edited in place.
- Slow work (image render, recording frames, network) runs off the UI and request paths, with a worker limit and a timeout.
- A slow viewer or client never slows the publisher or others: bounded queues, skip to the latest frame.
- Profile before you optimise: `go test -cpuprofile` on the measure test, then `go tool pprof -top -cum`. Quote the profile in the report.
