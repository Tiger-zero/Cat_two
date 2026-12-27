#!/usr/bin/env bash
# Match the release checks. A failed scanner or an unavailable database must fail the check.
set -eu
cd "$(dirname "$0")/.."

case "${1:-all}" in
  all|web|go) scope=${1:-all} ;;
  *) echo "Usage: bash scripts/check_security.sh [all|web|go]" >&2; exit 2 ;;
esac

failed=0
if [[ $scope != go ]]; then
  echo "Checking production web dependencies (high and critical)"
  if ! (cd web && pnpm audit --prod --audit-level=high); then
    echo "Web security check failed. Check the advisory or registry error above." >&2
    failed=1
  fi
fi

if [[ $scope != web ]]; then
  echo "Checking reachable vulnerabilities in ./cmd/memos"
  if ! go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./cmd/memos; then
    echo "Go security check failed. Check the report and access to https://vuln.go.dev." >&2
    failed=1
  fi
fi
exit "$failed"
