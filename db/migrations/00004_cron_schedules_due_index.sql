-- +goose Up
-- The leader of the scheduler looks for the schedules whose tick has come (spec 031). Only they are in the index.
create index cron_schedules_due_idx on cron_schedules (next_fire_at) where not paused;

-- +goose Down
drop index cron_schedules_due_idx;
