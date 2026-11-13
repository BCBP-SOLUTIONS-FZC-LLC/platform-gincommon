---
name: release
description: Cut a platform-gincommon release: pick the SemVer bump from [Unreleased], open the chore(release) PR, then tag the merged commit so release.yml publishes it. Use when asked to release / tag vX.Y.Z.
disable-model-invocation: true
argument-hint: [vX.Y.Z | vX.Y.Z-rc.N] (optional; derived from the CHANGELOG if omitted)
---

# Release

Requested version: `$ARGUMENTS` (if empty, work it out in step 1). The module path is `/v2`: a MAJOR bump would mean `/v3` and a module-path migration for every consumer. Stop and discuss that with the user, don't do it here.

## 1. Pre-flight

```bash
git fetch origin --tags && git switch main && git pull --ff-only
git log --oneline "$(git describe --tags --abbrev=0)"..HEAD
sed -n '/## \[Unreleased\]/,/^## \[/p' CHANGELOG.md
gh run list --branch main --workflow CI --limit 1   # main must be green
gh pr list --state open                             # anything that should go in first?
```

- `[Unreleased]` must not be empty, and every merged change since the last tag should have a bullet. If one is missing, add it in this release PR.
- Version: **PATCH** = `### Security` / `### Fixed` only. **MINOR** = anything additive (`### Added`/`### Changed` that is backward compatible: a new domain value, a new option, a new metric). **MAJOR** = removals or behaviour changes: stop (see above). If the user gave a version that disagrees, say so.
- If `main`'s Quality or Trivy job is red on advisories, do `/security-bump` first. The release workflow runs the same gates and will fail.

## 2. Release PR

Branch `chore/release-vX.Y.Z` from `main`. In `CHANGELOG.md`:

- Rename `## [Unreleased]` to `## [X.Y.Z] - <today, YYYY-MM-DD>`, and add a new empty `## [Unreleased]` above it.
- Under the new heading, add a versioning note, as in 2.3.0: `> **Versioning:** a MINOR release on the /v2 module path: additive only (<summary>). Nothing changes for existing services.` (Adjust for PATCH.)
- The link references at the bottom of the file haven't been updated since 1.2.0, and recent releases leave them alone. Don't touch them unless the user asks.

Check locally: `RELEASE_TAG=vX.Y.Z bash .github/scripts/verify-changelog-entry.sh` must pass (it sources `changelog-section.sh`; an `-rc.N` may use its base version's section).

Commit `chore(release): vX.Y.Z` with a body like `Moves <entries> (#PRs) from [Unreleased] into [X.Y.Z] - <date>.` and the session's attribution line. Open the PR (only when the user asks). Also update the *Current Status* section of `.claude/CLAUDE.md` (latest release, date, PR) in the same PR.

## 3. Tag (after the release PR is merged, only when the user asks)

```bash
git switch main && git pull --ff-only
git log --oneline -5        # find the merged chore(release) commit
git diff --stat <release-sha> HEAD -- internal pkg cmd go.mod go.sum   # if main moved on: tooling only?
git tag -a vX.Y.Z -m "vX.Y.Z" <release-sha> && git push origin vX.Y.Z
```

Tag the merged `chore(release)` commit by its SHA, so the tag matches its CHANGELOG section even if tooling PRs merged after it (as with v2.4.0). If library code changed after it, stop and ask the user: that code is not in the CHANGELOG section. The pre-push hook runs `make trivy` before the tag push goes out (a few minutes on a cold cache); let it run, since it's a last check of the image, or skip it with `SKIP_TRIVY=1`.

`verify-release-tag.sh` refuses a tag that isn't on HEAD of the checkout or isn't reachable from `origin/main`. Never tag a branch. If the release workflow is started manually, it must be from `main` or the tag.

Watch it: `gh run list --workflow release.yml --limit 1`, then `gh run watch <id> --exit-status`. The workflow runs verify → test/quality/image gates → trivy, smoke, interop → binaries → push (signed demo image, never `latest`) → publish (`checksums.txt` + Cosign bundle + GitHub release). If jobs fail within seconds, check `gh run view <id>` for a GitHub billing message before debugging.

## 4. Afterwards

- `gh release view vX.Y.Z`, and confirm the module resolves: `GOPRIVATE=github.com/BCBP-SOLUTIONS-FZC-LLC/* go list -m github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2@vX.Y.Z`.
- Tell the user which consumers need to act: platform-fastapicommon re-vendors `registry.json` (`GINCOMMON_REF=vX.Y.Z`) whenever the registry changed; services that asked for the change upgrade with `go get github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2@vX.Y.Z`; for security releases, all consumers.
