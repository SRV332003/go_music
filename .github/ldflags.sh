#!/usr/bin/env bash
# Prints the -ldflags for a CI build. For a release ($TAG set) it stamps the
# same main.version/commit/date/builtBy GoReleaser does (version without the
# leading "v"), which also turns on the self-updater. Other builds stay
# unstamped, so they never replace themselves.
set -euo pipefail
flags="-s -w"
if [ -n "${TAG:-}" ]; then
  flags="$flags -X main.version=${TAG#v}"
  flags="$flags -X main.commit=$(git rev-parse HEAD)"
  flags="$flags -X main.date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  flags="$flags -X main.builtBy=github-actions"
fi
echo "$flags"
