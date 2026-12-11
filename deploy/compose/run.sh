#!/bin/sh
# Runs aion against the local dependencies. Use it through `make run` or `make migrate`.
set -eu

[ -f .env ] || { echo "run: .env not found, run make dev-deps first" >&2; exit 1; }
set -a
. ./.env
set +a

export AION_DATABASE_URL="postgres://aion:${AION_DEV_POSTGRES_PASSWORD}@127.0.0.1:${AION_DEV_POSTGRES_PORT:-5432}/aion?sslmode=disable"
export AION_REDIS_URL="redis://127.0.0.1:6379/0"
export AION_S3_ENDPOINT="http://127.0.0.1:8333"
export AION_S3_ACCESS_KEY="${AION_DEV_S3_ACCESS_KEY}"
export AION_S3_SECRET_KEY="${AION_DEV_S3_SECRET_KEY}"
exec bin/aion "$@"
