-- name: GetTask :one
select * from tasks where id = $1;
