-- +goose Up
-- The time at which a client asked to cancel a task that was running (spec 028, ADR-0112).
alter table tasks add column cancel_requested_at timestamptz;

-- +goose Down
alter table tasks drop column cancel_requested_at;
