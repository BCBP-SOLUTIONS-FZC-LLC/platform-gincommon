#!/usr/bin/env bash
# PreToolUse (Edit|Write): refuse edits to generated files; they are overwritten
# by their generator and CI/pre-commit fail on drift.
set -uo pipefail
f=$(jq -r '.tool_input.file_path // empty')
case "$f" in
  */docs/observability/metric-registry.md)
    echo "docs/observability/metric-registry.md is generated: edit internal/obsregistry/registry.json and run 'make metrics-inventory' instead." >&2
    exit 2
    ;;
  */.docker-digests)
    echo ".docker-digests is generated: run 'make pin-base-images' (needs docker) instead of editing it." >&2
    exit 2
    ;;
esac
exit 0
