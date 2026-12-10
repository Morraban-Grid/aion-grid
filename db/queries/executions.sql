-- name: ListExecutions :many
select id, task_id, attempt_number, worker_id, started_at, finished_at, outcome, error
from executions
where task_id = $1
order by attempt_number, started_at;

-- name: OpenExecution :exec
insert into executions (id, task_id, attempt_number, worker_id, started_at) values ($1, $2, $3, $4, $5);

-- name: CloseExecution :exec
update executions set outcome = $2, error = $3, finished_at = $4 where id = $1;

-- name: FindOpenExecution :one
select id, task_id, attempt_number, worker_id, started_at
from executions
where task_id = $1 and finished_at is null
order by attempt_number desc
limit 1;

-- name: CountExecutions :one
select count(*) from executions where task_id = $1;
