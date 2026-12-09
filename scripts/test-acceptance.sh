#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
acceptance_env=$(mktemp "${TMPDIR:-/tmp}/cleanops-acceptance.XXXXXX")
acceptance_state=$(mktemp "${TMPDIR:-/tmp}/cleanops-acceptance-state.XXXXXX")
compose() { docker compose -p cleanops-acceptance --env-file "$acceptance_env" -f compose.yaml -f compose.acceptance.yaml "$@"; }
cleanup() { compose down --volumes --remove-orphans; rm -f "$acceptance_env" "$acceptance_state"; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cp .env.example "$acceptance_env"
export CLEANOPS_ACCEPTANCE_PORT="${CLEANOPS_ACCEPTANCE_PORT:-18080}"
compose up --build --wait --wait-timeout 120
python3 scripts/acceptance.py initial "http://localhost:$CLEANOPS_ACCEPTANCE_PORT" "$acceptance_state"
compose restart service
compose up -d --wait --wait-timeout 60 service
python3 scripts/acceptance.py restarted "http://localhost:$CLEANOPS_ACCEPTANCE_PORT" "$acceptance_state"
