-- name: InsertAuditEntry :exec
insert into audit_log (id, entity, entity_id, action, from_state, to_state, actor, reason, at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListAuditEntries :many
-- Newest first. A NULL filter is not applied.
select id, entity, entity_id, action, from_state, to_state, actor, reason, at
from audit_log
where (sqlc.narg(entity)::text is null or entity = sqlc.narg(entity))
  and (sqlc.narg(entity_id)::text is null or entity_id = sqlc.narg(entity_id))
  and (sqlc.narg(action)::text is null or action = sqlc.narg(action))
  and (sqlc.narg(actor)::text is null or actor = sqlc.narg(actor))
  and (sqlc.narg(from_at)::timestamptz is null or at >= sqlc.narg(from_at))
  and (sqlc.narg(to_at)::timestamptz is null or at <= sqlc.narg(to_at))
  and ((not sqlc.arg(has_after)::boolean) or (at, id) < (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
order by at desc, id desc
limit sqlc.arg(page_size);

-- name: DeleteAuditBefore :execrows
delete from audit_log
where id in (select a.id from audit_log a where a.at < $1 order by a.at limit $2);
