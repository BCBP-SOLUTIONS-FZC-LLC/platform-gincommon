---
name: security-bump
description: Fix govulncheck / Trivy findings: bump the Go toolchain, flagged modules and digest-pinned base images, add the CHANGELOG Security entry, and open the fix(security) PR. Use when CI's Quality (vuln-check) or Trivy job fails on an advisory.
disable-model-invocation: true
argument-hint: [target go version, e.g. 1.26.11] [CI run id with the findings]
---

# Security bump

Arguments: `$ARGUMENTS` (both optional).

## 1. Collect the findings

- If you were given a run id: `gh run view <id> --log-failed | grep -E "Vulnerability #|Fixed in|Found in|│ .* │ (CVE|GO)-"`. Otherwise run both scanners locally: `make vuln-check` (Go code), and `make trivy` (needs Docker; it builds the image and scans it with CI's Trivy version and settings, covering alpine packages and the binary's modules).
- Sort each finding into one of three groups:
  - **stdlib** (`net/http@go1.26.x`, `stdlib` in Trivy): needs the Go version that fixes it.
  - **module** (`golang.org/x/...`, any `go.mod` dependency): needs a version bump.
  - **OS package** in the runtime image (zlib, openssl, musl, ...): needs a re-pinned or newer `alpine`.
- Show the user the table (finding, severity, where it was found, fix version) before changing anything.

## 2. Branch

`git switch -c fix/security-<yyyy-mm-dd> main` (pull `main` first).

## 3. Apply the fixes

**Go toolchain** (stdlib findings, target `go1.X.Y`): change the version in every place that pins it:
- `go.mod`: `toolchain go1.X.Y`. Leave the `go 1.26.0` directive alone, because raising it forces every consumer to upgrade.
- `Dockerfile`: `FROM golang:1.X.Y-alpine@...` (re-pinned below).
- `README.md`: the header line (`toolchain go1.X.Y`), the "does not force consumers onto 1.X.Y" note, the "toolchain line is fetched automatically" line, and the Dockerfile description.
- `.claude/CLAUDE.md`: the module line at the top (`toolchain go1.X.Y`).
- Check with `grep -rn "1\.26\.[0-9]" --exclude-dir=.git . | grep -v CHANGELOG`. The workflows use `go-version-file: go.mod`, so they pick it up automatically.

**Modules**: `go get <module>@<fixed version>`, then `go mod tidy`. Indirect dependencies (e.g. `golang.org/x/crypto // indirect`) are bumped the same way. If the fix is only a pseudo-version, use it and say so in the CHANGELOG. Re-run `make vuln-check`.

**Base images**: `make pin-base-images` (Docker must be running; ask the user to start it if `docker info` fails). It re-resolves every `FROM` tag to its current digest and rewrites `.docker-digests`. Never edit that file by hand (a hook blocks it). If the runtime `alpine:3.X` is end-of-life or has no fixed package, move the Dockerfile to the next supported minor version first (README notes `alpine:3.21` reaches end of support around Nov 2026), then re-pin.

## 4. Verify

```bash
make vuln-check
make ci              # fmt, tidy, vet, lint, metrics-lint, race + coverage (≥ 98%), build
make trivy           # CI's image CVE gate (needs docker); the pre-push hook runs it too
make test-smoke-image   # image size gate + /health + /metrics; needs docker and GNU timeout (macOS: brew install coreutils), else leave it to CI
```
Every finding from step 1 should be gone. Anything that remains needs a fix that doesn't exist yet: tell the user, and don't add an ignore without asking.

## 5. CHANGELOG, commit, PR (commit/push only when the user asks)

Under `## [Unreleased]`, add a `### Security` heading (placed before `### Changed`), with one bullet per group: the finding IDs, the impact on library code (for stdlib: which public functions reach it, copied from govulncheck's traces), and the new version. For Go fixes add: "Consumers should build with go1.X.Y; the `go` directive is unchanged."

Commit `fix(security): go1.X.Y, <modules>, re-pin base images`, ending with the session's attribution line. The PR body has the findings table, what changed, and the verification results. Tell the user that this PR unblocks every other open PR (their Quality/Trivy jobs fail on the same advisories), so merge it first and then re-run their CI (`gh run rerun <id> --failed`).

## 6. Follow-ups to tell the user

- Release: a PATCH, or MINOR if unreleased features are already waiting in `[Unreleased]` (use `/release`).
- For a stdlib fix, the consuming services (the 11 IAM services, see README → *Platform dependencies*) must build with the fixed Go version, whether or not they take the new library release. platform-fastapicommon's image may also need the same alpine re-pin.
