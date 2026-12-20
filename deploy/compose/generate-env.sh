#!/bin/sh
# Adds the missing local secrets to the env file. Existing values are never changed (ADR-0074).
set -eu

file=${1:-.env}
umask 077
touch "$file"
chmod 600 "$file"
# Make sure appended lines do not join an unfinished last line.
[ -z "$(tail -c1 "$file")" ] || echo >>"$file"

add() { # name, number of random bytes
	grep -q "^$1=." "$file" && return 0
	echo "$1=$(od -An -N"$2" -tx1 /dev/urandom | tr -d ' \n')" >>"$file"
}

add AION_DEV_POSTGRES_PASSWORD 24
add AION_DEV_HYDRA_SYSTEM_SECRET 32
add AION_DEV_S3_ACCESS_KEY 10
add AION_DEV_S3_SECRET_KEY 24
add AION_GATEWAY_TOKEN 24
# The first administrator of `make up` (ADR-0143).
add AION_ADMIN_PASSWORD 16
# The user admin of Grafana (ADR-0144).
add AION_GRAFANA_PASSWORD 16
