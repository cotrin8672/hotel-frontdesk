-- name: ListRates :many
SELECT id, room_type, unit, amount, child_amount, weekdays, starts_on, ends_on
FROM room_rates
WHERE removed_at IS NULL
ORDER BY room_type, (starts_on IS NOT NULL), starts_on, id;

-- name: AddRate :exec
INSERT INTO room_rates (room_type, unit, amount, child_amount, weekdays, starts_on, ends_on, created_by)
VALUES (sqlc.arg(room_type)::text, sqlc.arg(unit)::text, sqlc.arg(amount)::int, sqlc.narg(child_amount)::int,
    sqlc.arg(weekdays)::int[], sqlc.narg(starts_on)::date, sqlc.narg(ends_on)::date, sqlc.arg(actor)::bigint);

-- name: RemoveRate :execrows
UPDATE room_rates SET removed_at = now(), removed_by = sqlc.arg(actor)::bigint
WHERE id = sqlc.arg(id) AND removed_at IS NULL;

-- Priority: date range, then weekday restriction, then newest registration; NULL rate means no rate for that night.
-- name: NightRates :many
SELECT n.night::date AS night, COALESCE(r.unit, '')::text AS unit, COALESCE(r.amount, 0)::int AS amount, r.child_amount, (r.id IS NOT NULL)::boolean AS found
FROM generate_series(sqlc.arg(from_date)::date, sqlc.arg(to_date)::date - 1, '1 day') n(night)
LEFT JOIN LATERAL (
    SELECT rt.id, rt.unit, rt.amount, rt.child_amount
    FROM room_rates rt
    WHERE rt.removed_at IS NULL
      AND rt.room_type = sqlc.arg(room_type)::text
      AND (rt.starts_on IS NULL OR (rt.starts_on <= n.night::date AND n.night::date < rt.ends_on))
      AND EXTRACT(isodow FROM n.night)::int = ANY(rt.weekdays)
    ORDER BY (rt.starts_on IS NOT NULL) DESC, (cardinality(rt.weekdays) < 7) DESC, rt.id DESC
    LIMIT 1
) r ON true
ORDER BY 1;

-- name: ListRoomTypes :many
SELECT name FROM room_types ORDER BY name;

-- name: ListPaymentMethods :many
SELECT name, active FROM payment_methods ORDER BY id;

-- name: SavePaymentMethod :exec
INSERT INTO payment_methods (name, active) VALUES (sqlc.arg(name)::text, sqlc.arg(active)::boolean)
ON CONFLICT (name) DO UPDATE SET active = EXCLUDED.active;

-- name: ListPayments :many
SELECT p.id, p.amount, p.paid_on, p.method, p.reference,
       (p.confirmed_at IS NOT NULL)::boolean AS confirmed,
       (p.voided_at IS NOT NULL)::boolean AS voided,
       p.void_reason, s.login_id AS staff
FROM payments p JOIN staff s ON s.id = p.created_by
WHERE p.reservation_id = $1
ORDER BY p.id;

-- name: AddPayment :execrows
INSERT INTO payments (reservation_id, amount, paid_on, method, reference, created_by, confirmed_by, confirmed_at)
SELECT sqlc.arg(reservation_id)::uuid, sqlc.arg(amount)::int, sqlc.arg(paid_on)::date, sqlc.arg(method)::text,
    sqlc.arg(reference)::text, sqlc.arg(actor)::bigint,
    CASE WHEN sqlc.arg(confirmed)::boolean THEN sqlc.arg(actor)::bigint END,
    CASE WHEN sqlc.arg(confirmed)::boolean THEN now() END
WHERE EXISTS (SELECT 1 FROM payment_methods m WHERE m.name = sqlc.arg(method)::text AND m.active);

-- name: ConfirmPayment :execrows
UPDATE payments SET confirmed_by = sqlc.arg(actor)::bigint, confirmed_at = now()
WHERE id = sqlc.arg(id) AND reservation_id = sqlc.arg(reservation_id)::uuid
  AND confirmed_at IS NULL AND voided_at IS NULL;

-- name: VoidPayment :execrows
UPDATE payments SET voided_by = sqlc.arg(actor)::bigint, voided_at = now(), void_reason = sqlc.arg(reason)::text
WHERE id = sqlc.arg(id) AND reservation_id = sqlc.arg(reservation_id)::uuid
  AND voided_at IS NULL;
