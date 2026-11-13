#!/usr/bin/env bash
# PostToolUse (Edit|Write): keep files in the state the pre-commit hook and CI expect.
#   *.go                               → gofmt -w (make fmt-check gates commits and CI)
#   internal/obsregistry/registry.json → make metrics-inventory (regenerates
#                                        docs/observability/metric-registry.md)
# Failures are reported back to Claude (exit 2) but never undo the edit.
set -uo pipefail
f=$(jq -r '.tool_input.file_path // empty')
[ -n "$f" ] || exit 0
root="${CLAUDE_PROJECT_DIR:-$(pwd)}"

case "$f" in
  *.go)
    if ! out=$(gofmt -w "$f" 2>&1); then
      echo "gofmt failed on $f: $out" >&2
      exit 2
    fi
    ;;
  */internal/obsregistry/registry.json)
    if ! out=$(make -C "$root" metrics-inventory 2>&1); then
      echo "registry.json edited but 'make metrics-inventory' failed (registry likely invalid):" >&2
      echo "$out" | tail -20 >&2
      exit 2
    fi
    ;;
esac
exit 0
