-- name: UpsertWorker :exec
insert into workers (id, runtime, hostname, queues, concurrency, status, last_heartbeat_at, running_count, started_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
on conflict (id) do update set
    runtime = excluded.runtime, hostname = excluded.hostname, queues = excluded.queues,
    concurrency = excluded.concurrency, status = excluded.status, last_heartbeat_at = excluded.last_heartbeat_at,
    running_count = excluded.running_count, started_at = excluded.started_at;

-- name: BeatWorker :one
-- Stores a heartbeat and returns the status the row had before. A stopped worker stays stopped.
with old as (
    select o.id, o.status from workers o where o.id = $1 for update
)
update workers w
set last_heartbeat_at = $3, running_count = $4,
    status = case when old.status = 'stopped' then old.status else $2 end
from old
where w.id = old.id
returning old.status as previous;

-- name: SetWorkerStatus :exec
update workers set status = $2, last_heartbeat_at = $3, running_count = $4 where id = $1;

-- name: MarkWorkersLost :many
update workers set status = 'lost'
where status in ('active', 'draining') and last_heartbeat_at < $1
returning id, last_heartbeat_at;

-- name: DeleteOldWorkers :execrows
delete from workers where status in ('lost', 'stopped') and last_heartbeat_at < $1;

-- name: ListWorkers :many
select id, runtime, hostname, queues, concurrency, status, last_heartbeat_at, running_count, started_at
from workers
where (sqlc.narg(status)::text is null or status = sqlc.narg(status))
  and (sqlc.narg(runtime)::text is null or runtime = sqlc.narg(runtime))
  and ((not sqlc.arg(has_after)::boolean) or (started_at, id) < (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
order by started_at desc, id desc
limit sqlc.arg(page_size);

-- name: CountWorkers :many
select runtime, status, count(*) as workers from workers group by runtime, status;
