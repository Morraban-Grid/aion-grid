-- +goose Up
-- The audit list is newest first (spec 032).
create index audit_log_at_id_idx on audit_log (at desc, id desc);
-- The retention job looks for the tasks that ended a long time ago.
create index tasks_ended_updated_at_idx on tasks (updated_at)
    where status in ('succeeded', 'failed', 'dead', 'cancelled');
-- The built-in daily schedule of the retention job, first at the next 03:00 UTC (ADR-0118, ADR-0119).
insert into cron_schedules (id, name, cron_expr, timezone, task_type, payload, priority, paused, last_fired_at, next_fire_at)
values ('019b0000-0000-7000-8000-000000000001', 'system.retention', '0 3 * * *', 'UTC', 'system.retention', '{}', 'low', false, null,
    (date_trunc('day', now() at time zone 'UTC') + interval '3 hours'
        + case when (now() at time zone 'UTC')::time >= time '03:00' then interval '1 day' else interval '0' end) at time zone 'UTC');

-- +goose Down
delete from cron_schedules where id = '019b0000-0000-7000-8000-000000000001';
drop index tasks_ended_updated_at_idx;
drop index audit_log_at_id_idx;
