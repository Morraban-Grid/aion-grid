-- name: ListExecutions :many
select id, task_id, attempt_number, worker_id, started_at, finished_at, outcome, error
from executions
where task_id = $1
order by attempt_number, started_at;
