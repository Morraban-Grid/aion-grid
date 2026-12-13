-- name: InsertSchedule :exec
insert into cron_schedules (id, name, cron_expr, timezone, task_type, payload, priority, paused, last_fired_at, next_fire_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetSchedule :one
select * from cron_schedules where id = $1;

-- name: GetScheduleForUpdate :one
select * from cron_schedules where id = $1 for update;

-- name: ListSchedules :many
select * from cron_schedules
where (not sqlc.arg(has_after)::boolean) or (name, id) > (sqlc.arg(after_name)::text, sqlc.arg(after_id)::uuid)
order by name, id
limit sqlc.arg(page_size);

-- name: UpdateSchedule :exec
update cron_schedules
set name = $2, cron_expr = $3, timezone = $4, task_type = $5, payload = $6, priority = $7, paused = $8,
    last_fired_at = $9, next_fire_at = $10
where id = $1;

-- name: DeleteSchedule :execrows
delete from cron_schedules where id = $1;

-- name: ClaimDueSchedules :many
-- The schedules whose tick has come, oldest first, locked and skipping the ones that another transaction holds.
select * from cron_schedules
where not paused and next_fire_at <= $1
order by next_fire_at, id
limit $2
for update skip locked;
