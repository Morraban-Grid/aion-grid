-- name: GetTask :one
select * from tasks where id = $1;

-- name: InsertTask :exec
insert into tasks (
    id, type, priority, status, payload, process_at, timeout_seconds, max_retries, attempt_count,
    idempotency_key, client_id, trace_id, created_at, updated_at
) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: InsertOutboxEvent :exec
insert into outbox_events (id, task_id, kind, created_at) values ($1, $2, $3, $4);

-- name: FindLiveKey :one
select k.body_hash, k.task_id, t.status
from idempotency_keys k
join tasks t on t.id = k.task_id
where k.client_id = $1 and k.key = $2 and k.expires_at > sqlc.arg(now)::timestamptz;

-- name: ClaimKey :execrows
-- Inserts the key, or takes over an expired one (ADR-0080). No row means that it is held.
insert into idempotency_keys (client_id, key, body_hash, task_id, expires_at)
values ($1, $2, $3, $4, $5)
on conflict (client_id, key) do update
set body_hash = excluded.body_hash, task_id = excluded.task_id, expires_at = excluded.expires_at
where idempotency_keys.expires_at <= sqlc.arg(now)::timestamptz;
