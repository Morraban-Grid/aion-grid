-- +goose Up
-- The scheduler looks for the tasks that wait for their time (spec 024). Only they are in the index.
create index tasks_scheduled_process_at_idx on tasks (process_at) where status = 'scheduled';

-- +goose Down
drop index tasks_scheduled_process_at_idx;
