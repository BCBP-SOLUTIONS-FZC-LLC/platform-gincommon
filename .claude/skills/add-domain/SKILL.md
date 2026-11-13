---
name: add-domain
description: Add a value to the approved observability `domain` label vocabulary (registry.json) with all companion files, verify it, and open the PR. Use when a service asks for a new domain (e.g. "add an llm domain").
disable-model-invocation: true
argument-hint: <domain> [why / requesting service]
---

# Add an observability domain

Add `$ARGUMENTS` to the approved `domain` vocabulary. The first word is the domain; the rest is the reason (the requesting service, the governance decision). If no reason was given, ask for one: it goes in the CHANGELOG and the PR.

Previous examples to copy: `bff` (#49), `portal` (#51, `98957b8`), `llm` (#54). Run `git show 98957b8` if anything below is unclear.

## 0. Check the request

- The value must match `^[a-z][a-z0-9_-]{0,62}$` (same rule as platform-events / platform-pgcommon). Prefer one short lowercase word, using `_` instead of `-` (as in `tender_management`).
- `obsregistry.Default().Domains()` must not already contain it, and nothing similar should exist (tell the user about near-duplicates, e.g. `doc` vs `documents`).
- Observability governance has the final say. Ask the user whether it's approved. If it isn't, still do the work, but open the PR as a **draft** with a top line `> **Draft: pending observability governance approval of \`<domain>\` as a domain.**`.
- Domains are only ever added. Removing or renaming one is a breaking (MAJOR) change, because services panic at startup on an unknown domain. Don't do that through this skill.

## 1. Branch

`git switch -c feat/add-<domain>-domain main` (the working tree must be clean; pull `main` first).

## 2. The six files (all edits are additive; append the new domain **last**)

| File | Change |
|---|---|
| `internal/obsregistry/registry.json` | Append `"<domain>"` to `labels.domain.values` (add a comma to the previous last entry). Change nothing else. |
| `docs/observability/metric-registry.md` | **Generated**: run `make metrics-inventory`. Never edit it by hand. |
| `docs/lld/platform-gincommon-lld.md` | The `domain` row of the "Key label vocabularies" table: append `` , `<domain>` ``. |
| `.env-example` | The `OBSERVABILITY_DOMAIN` comment lists every domain: append it, re-wrapping the comment at about 80 columns if needed. |
| `test/unit/obsregistry/registry_test.go` | `TestDomains_Vocabulary`'s `want` slice: append `"<domain>"`. |
| `CHANGELOG.md` | Under `## [Unreleased]`, add a `### Changed` heading (or reuse it) with one bullet: `- **Registry: \`<domain>\` added to the approved \`domain\` label vocabulary** (\`internal/obsregistry/registry.json\`). <who uses it and why; the Tier 3 prefix \`<domain>_<service>_*\`>. \`docs/observability/metric-registry.md\` regenerated via \`make metrics-inventory\`.` |

Check that nothing else lists the domains: `grep -rn '`portal`\|"portal"\|bff, portal' . --exclude-dir=.git` (use the current last domain). Anything other than the files above and older CHANGELOG entries needs updating too. The `Domain vocabulary` line in `.claude/CLAUDE.md` → *Current Status* should mention the new value as unreleased.

## 3. Verify

```bash
make metrics-lint
go test -count=1 ./test/unit/obsregistry/... ./test/unit/platformmetrics/... ./test/unit/identity/...
OBSERVABILITY_DOMAIN=<domain> go test -count=1 ./test/unit/gincommon/...
```

If the requester named their service, check their metric prefix with a throwaway `main` under `cmd/_tmpcheck/` (delete it afterwards) that prints `obsregistry.Default().IsDomain("<domain>")` and `obsregistry.ServicePrefix("<domain>", "<service>")`. `ServicePrefix` drops a domain that the service name already starts with, so `llm` + `llm-retrieval-generation` → `llm_retrieval_generation_`. Report the prefix to the user.

`git diff --stat` should show exactly the six files (seven with CLAUDE.md).

## 4. Commit and PR (only when the user asks)

Commit title: `feat(obsregistry): add <domain> to the approved domain vocabulary`. The body gives the reason, then one bullet per file (copy `98957b8`'s layout), and ends with the session's attribution line. The pre-commit hook re-runs tidy, fmt, lint and the registry/inventory checks.

The PR body has these sections: **Why** (the requester's problem, e.g. "can't start with metrics on"), **Changes** ("same shape as #51"), **Verification** (the commands above and the prefix check), and **After merge** (below). Use a draft if governance hasn't approved yet. When approval arrives: replace the draft line with `> Observability governance approved \`<domain>\` as a domain.`, then run `gh pr ready <n>`. Every path needs a review from the platform team (CODEOWNERS).

If every CI job fails within seconds, look at `gh run view <id>`: a "payments have failed / spending limit" message is a GitHub billing problem, not the change.

## 5. Tell the user what comes after merge

1. **Release** a MINOR version (additive), with a `chore(release): vX.Y.0` PR: the CHANGELOG `[Unreleased]` entry becomes `## [X.Y.0] - <date>` with a `> **Versioning:** a MINOR release on the /v2 module path: additive only (one new domain value).` note, then tag it. The tag must point at HEAD and be reachable from `origin/main`.
2. **platform-fastapicommon** copies `registry.json` byte for byte (`make gincommon-parity` fails if it's edited there first): copy the new registry in, set `GINCOMMON_REF` to the new tag, update its test that pins the domain list, release.
3. **Requesting service**: upgrade the library (gincommon `go get .../v2@vX.Y.0` or the new fastapicommon), set `OBSERVABILITY_DOMAIN=<domain>` (and `ENABLE_METRICS=true` on fastapicommon), and re-run whatever was blocked.
