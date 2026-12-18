-- name: InsertUser :exec
insert into users (id, email, password_hash, role, active, created_at, updated_at)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: GetUser :one
select * from users where id = $1;

-- name: GetUserByEmail :one
select * from users where email = $1;

-- name: ListUsers :many
-- Newest first: the identifiers are UUIDv7.
select * from users
where (not sqlc.arg(has_after)::boolean) or id < sqlc.arg(after_id)::uuid
order by id desc
limit sqlc.arg(page_size);

-- name: LockActiveAdmins :many
-- In one order for every transaction, so that two changes cannot wait for each other.
select id from users where role = 'admin' and active order by id for update;

-- name: UpdateUser :exec
update users set role = $2, active = $3, updated_at = $4 where id = $1;
