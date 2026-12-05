-- +goose Up
-- Identifiers and times are supplied by the application. See ADR-0080 and ADR-0081.
create extension if not exists citext;

create table tasks (
    id              uuid primary key,
    type            text not null,
    priority        text not null check (priority in ('critical', 'high', 'default', 'low')),
    status          text not null check (status in ('pending', 'scheduled', 'queued', 'running',
                        'succeeded', 'retrying', 'failed', 'dead', 'cancelled')),
    payload         jsonb not null,
    process_at      timestamptz,
    timeout_seconds integer not null check (timeout_seconds > 0),
    max_retries     integer not null check (max_retries >= 0),
    attempt_count   integer not null check (attempt_count >= 0),
    result          jsonb,
    result_refs     jsonb,
    last_error      text,
    idempotency_key text,
    client_id       text not null,
    trace_id        text,
    created_at      timestamptz not null,
    updated_at      timestamptz not null,
    finished_at     timestamptz
);
create index tasks_status_created_at_idx on tasks (status, created_at);
create index tasks_type_created_at_idx on tasks (type, created_at);

create table idempotency_keys (
    client_id  text not null,
    key        text not null,
    body_hash  text not null,
    task_id    uuid not null references tasks (id) on delete cascade,
    expires_at timestamptz not null,
    primary key (client_id, key)
);
create index idempotency_keys_task_id_idx on idempotency_keys (task_id);

create table executions (
    id             uuid primary key,
    task_id        uuid not null references tasks (id) on delete cascade,
    attempt_number integer not null check (attempt_number > 0),
    worker_id      uuid not null,
    started_at     timestamptz not null,
    finished_at    timestamptz,
    outcome        text check (outcome in ('succeeded', 'retryable_error', 'permanent_error',
                       'timeout', 'cancelled', 'lost', 'requeued')),
    error          text
);
create index executions_task_id_attempt_number_idx on executions (task_id, attempt_number);

create table outbox_events (
    id           uuid primary key,
    task_id      uuid not null references tasks (id) on delete cascade,
    kind         text not null check (kind in ('enqueue', 'cancel')),
    created_at   timestamptz not null,
    published_at timestamptz
);
create index outbox_events_task_id_idx on outbox_events (task_id);
create index outbox_events_unpublished_idx on outbox_events (created_at) where published_at is null;

create table cron_schedules (
    id            uuid primary key,
    name          text not null unique,
    cron_expr     text not null,
    timezone      text not null,
    task_type     text not null,
    payload       jsonb not null,
    priority      text not null check (priority in ('critical', 'high', 'default', 'low')),
    paused        boolean not null,
    last_fired_at timestamptz,
    next_fire_at  timestamptz
);

create table workers (
    id                uuid primary key,
    runtime           text not null check (runtime in ('go', 'python')),
    hostname          text not null,
    queues            text[] not null,
    concurrency       integer not null check (concurrency > 0),
    status            text not null check (status in ('active', 'draining', 'lost', 'stopped')),
    last_heartbeat_at timestamptz not null,
    running_count     integer not null check (running_count >= 0),
    started_at        timestamptz not null
);
create index workers_status_last_heartbeat_at_idx on workers (status, last_heartbeat_at);

create table audit_log (
    id         uuid primary key,
    entity     text not null,
    entity_id  text not null,
    action     text not null,
    from_state text,
    to_state   text,
    actor      text not null,
    reason     text,
    at         timestamptz not null
);
create index audit_log_entity_entity_id_at_idx on audit_log (entity, entity_id, at);

create table users (
    id            uuid primary key,
    email         citext not null unique,
    password_hash text not null,
    role          text not null check (role in ('admin', 'viewer')),
    active        boolean not null,
    created_at    timestamptz not null,
    updated_at    timestamptz not null
);

create table oauth_clients (
    client_id  text primary key,
    name       text not null,
    scopes     text[] not null,
    created_by uuid not null,
    created_at timestamptz not null,
    revoked_at timestamptz
);

-- +goose Down
drop table oauth_clients, users, audit_log, workers, cron_schedules, outbox_events, executions,
    idempotency_keys, tasks;
drop extension citext;
