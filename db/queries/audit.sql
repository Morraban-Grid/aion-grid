-- name: InsertAuditEntry :exec
insert into audit_log (id, entity, entity_id, action, from_state, to_state, actor, reason, at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9);
