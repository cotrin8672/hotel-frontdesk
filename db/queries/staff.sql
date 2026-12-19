-- name: CreateAdmin :exec
INSERT INTO staff (login_id, password_hash, role) VALUES ($1, $2, 'admin');

-- name: Credentials :one
SELECT id, password_hash, auth_version FROM staff WHERE login_id = $1 AND active;

-- name: CurrentStaff :one
SELECT id, login_id, role, must_change, auth_version FROM staff WHERE id = $1 AND auth_version = $2 AND active;

-- name: ListStaff :many
SELECT login_id, role, active, must_change FROM staff ORDER BY active DESC, login_id;

-- name: AddStaff :one
INSERT INTO staff (login_id, password_hash, role, must_change)
VALUES ($1, $2, $3, true) ON CONFLICT DO NOTHING RETURNING id;

-- name: SetActive :one
UPDATE staff SET active = $2, auth_version = auth_version + 1
WHERE login_id = $1 AND active <> $2 RETURNING id;

-- name: ResetPassword :one
UPDATE staff SET password_hash = $2, must_change = true, auth_version = auth_version + 1
WHERE login_id = $1 AND active RETURNING id;

-- name: ChangePassword :one
UPDATE staff SET password_hash = $2, must_change = false, auth_version = auth_version + 1
WHERE id = $1 AND auth_version = $3 AND active RETURNING id;

-- name: StaffEvent :exec
INSERT INTO staff_history (actor_id, subject_id, action) VALUES ($1,$2,$3);
