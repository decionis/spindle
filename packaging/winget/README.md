# winget manifests

| Path | Purpose |
| --- | --- |
| `template/` | The three manifest files with `@VERSION@`, `@X64_URL@`, `@X64_SHA256@`, `@ARM64_URL@`, `@ARM64_SHA256@` placeholders. |
| `manifests/d/Decionis/Spindle/0.11.0/` | The first-submission example, kept as the expected output of the renderer for 0.11.0. |

`scripts/winget_manifest.py render` fills the template from a release's `checksums.txt`.
The workflow `.github/workflows/winget.yml` (called by `release.yml` after goreleaser) uses it only for the very first submission
(when `Decionis.Spindle` is not yet in `microsoft/winget-pkgs`). Later versions are made with
`wingetcreate update`. See `docs/install.md`.

Change the template only together with the 0.11.0 example: `python3 scripts/test_winget_manifest.py`
fails when the renderer's output for 0.11.0 differs from the example folder.

## Publish an existing release

No new release is needed. The owner runs:

```sh
gh workflow run winget.yml --ref master -f version=v0.12.0
```

The run checks that the release exists, is not a draft or pre-release, and has the two Windows zips and
`checksums.txt`, then skips if `WINGET_TOKEN` is unset or the version is already in `winget-pkgs`.

The checked-in 0.11.0 folder can also be submitted by hand:
`wingetcreate submit packaging/winget/manifests/d/Decionis/Spindle/0.11.0`.
winget accepts the newest version first, so submitting 0.12.0 is the better first step.
