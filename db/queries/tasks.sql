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

-- name: TaskExists :one
select exists (select 1 from tasks where id = $1);

-- name: ListTasks :many
-- Newest first. A null filter does not filter; after_* continue from a cursor.
select id, type, status, priority, attempt_count, last_error, process_at, created_at, updated_at, finished_at
from tasks
where (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(type)::text is null or type = sqlc.narg(type))
  and (sqlc.narg(priority)::text is null or priority = sqlc.narg(priority))
  and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from))
  and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to))
  and (sqlc.narg(after_created_at)::timestamptz is null
       or (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
order by created_at desc, id desc
limit sqlc.arg(page_size);

-- name: ClaimOutboxEvents :many
select e.id, e.task_id, e.kind, e.created_at
from outbox_events e
join tasks t on t.id = e.task_id
where e.published_at is null
order by e.created_at, e.id
limit $1
for update of e, t skip locked;

-- name: ClaimDueScheduled :many
-- The scheduled tasks whose time has come, oldest first, locked and skipping the ones another
-- scheduler or worker holds.
select * from tasks
where status = 'scheduled' and process_at <= $1
order by process_at, id
limit $2
for update skip locked;

-- name: MarkEventPublished :exec
update outbox_events set published_at = $2 where id = $1;

-- name: UpdateTaskStatus :exec
update tasks set status = $2, updated_at = $3, finished_at = $4 where id = $1;

-- name: UpdateTaskCancelRequested :exec
update tasks set cancel_requested_at = $2, updated_at = $3 where id = $1;

-- name: GetTaskForUpdate :one
select * from tasks where id = $1 for update;

-- name: UpdateTaskExecution :exec
update tasks
set status = $2, attempt_count = $3, result = $4, result_refs = $5, last_error = $6, updated_at = $7, finished_at = $8
where id = $1;

-- name: ListDLQ :many
-- Newest first, only the tasks in the dead letter queue. A null filter does not filter.
select id, type, status, priority, attempt_count, last_error, process_at, created_at, updated_at, finished_at
from tasks
where status in ('failed', 'dead')
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(type)::text is null or type = sqlc.narg(type))
  and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from))
  and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to))
  and (sqlc.narg(after_created_at)::timestamptz is null
       or (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
order by created_at desc, id desc
limit sqlc.arg(page_size);

-- name: ClaimDLQByIDs :many
-- The tasks of the list that are in the dead letter queue, locked and skipping the ones that another
-- transaction holds.
select * from tasks
where id = any(sqlc.arg(ids)::uuid[]) and status in ('failed', 'dead')
order by created_at, id
for update skip locked;

-- name: ClaimDLQByFilter :many
-- Oldest first, locked and skipping the ones that another transaction holds.
select * from tasks
where status in ('failed', 'dead')
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(type)::text is null or type = sqlc.narg(type))
  and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from))
  and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to))
order by created_at, id
limit sqlc.arg(claim_size)
for update skip locked;

-- name: CountDLQ :one
select count(*) from tasks
where status in ('failed', 'dead')
  and (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(type)::text is null or type = sqlc.narg(type))
  and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from))
  and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to));

-- name: UpdateTaskRetried :exec
update tasks set status = $2, attempt_count = $3, updated_at = $4, finished_at = $5 where id = $1;

-- name: DeleteEndedTasks :execrows
-- Retention (spec 032): the executions, outbox events and idempotency keys of a task go with it.
delete from tasks
where id in (
    select t.id from tasks t
    where t.status in ('succeeded', 'failed', 'dead', 'cancelled') and t.updated_at < $1
    order by t.updated_at
    limit $2
    for update skip locked
);

-- name: DeletePublishedEvents :execrows
delete from outbox_events
where id in (select e.id from outbox_events e where e.published_at < $1 limit $2);

-- name: DeleteExpiredKeys :execrows
delete from idempotency_keys
where (client_id, key) in (select k.client_id, k.key from idempotency_keys k where k.expires_at < $1 limit $2);

-- name: OutboxBacklog :one
-- The messages not published and the age of the oldest (spec 051).
select count(*) as pending,
    coalesce(extract(epoch from now() - min(created_at)), 0)::double precision as age_seconds
from outbox_events
where published_at is null;
