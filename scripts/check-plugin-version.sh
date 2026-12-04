#!/usr/bin/env bash
# Fail if .claude-plugin/plugin.json has a version other than the release version.
# Usage: check-plugin-version.sh <version without v> [is-snapshot]
# The check is skipped when the second argument is "true" (goreleaser snapshot build).
set -euo pipefail

want="${1:?usage: check-plugin-version.sh <version> [is-snapshot]}"
if [[ "${2:-false}" == "true" ]]; then
  echo "snapshot build: plugin version check skipped"
  exit 0
fi
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
have="$(jq -r '.version' "$root/.claude-plugin/plugin.json")"
if [[ "$have" != "$want" ]]; then
  echo "plugin.json version is $have but the release version is $want: update .claude-plugin/plugin.json" >&2
  exit 1
fi
echo "plugin.json version $have matches the release"
