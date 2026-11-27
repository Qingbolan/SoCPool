#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
set -a
source .env
source .local/soclaas/keys.env
set +a
export DATABASE_URL="${SOCPOOL_SOCLAAS_DATABASE_URL:-postgres:///socpool_soclaas?host=/tmp}"
exec bin/socpool-local -config configs/soclaas.yaml "$@"
