-- name: CreateDraft :one
INSERT INTO reservations (booker_name, booker_kana, phone, email, check_in, check_out, adults, children, notes,
    arrival_time, parking, breakfast, dinner, parking_count, breakfast_count, dinner_count, charge, charge_override)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
RETURNING *;

-- name: UpdateDraft :one
UPDATE reservations SET booker_name=$1, booker_kana=$2, phone=$3, email=$4, check_in=$5, check_out=$6,
    adults=$7, children=$8, notes=$9, arrival_time=$10, parking=$11, breakfast=$12,
    dinner=$13, parking_count=$14, breakfast_count=$15, dinner_count=$16,
    charge=$17, charge_override=$18,
    version=reservations.version+1, updated_at=now()
WHERE reservations.id=sqlc.arg(id) AND reservations.version=sqlc.arg(version) AND state IN ('draft','confirmed','staying')
RETURNING *;

-- name: ListDrafts :many
SELECT id, reservation_no, booker_name, booker_kana, check_in, check_out, adults, children,
       COALESCE((SELECT string_agg(DISTINCT rr.room_type, '、') FROM reservation_rooms rr WHERE rr.reservation_id = reservations.id AND rr.room_type <> '' AND rr.removed_at IS NULL), '')::text AS room_type,
       (SELECT count(*) FROM reservation_rooms rr WHERE rr.reservation_id = reservations.id AND rr.removed_at IS NULL)::int AS room_count,
       parking, breakfast, dinner, updated_at, state, count(*) OVER() AS total
FROM reservations WHERE state = 'draft'
AND (sqlc.narg(date_from)::date IS NULL OR check_in >= sqlc.narg(date_from))
AND (sqlc.narg(date_to)::date IS NULL OR check_in <= sqlc.narg(date_to))
AND (sqlc.arg(search)::text = '' OR reservation_no = sqlc.arg(search)
    OR strpos(lower(pg_catalog.normalize(booker_name,'NFKC')),lower(sqlc.arg(search))) > 0
    OR strpos(lower(pg_catalog.normalize(booker_kana,'NFKC')),lower(sqlc.arg(search))) > 0
    OR (sqlc.arg(digits)::text <> '' AND regexp_replace(pg_catalog.normalize(phone,'NFKC'),'[^0-9]','','g') = sqlc.arg(digits)))
ORDER BY CASE WHEN sqlc.arg(by_date)::boolean THEN check_in END ASC,
         CASE WHEN NOT sqlc.arg(by_date) THEN created_at END DESC, reservation_no
LIMIT 50 OFFSET sqlc.arg(page_offset);

-- name: GetDraft :one
SELECT * FROM reservations WHERE id = $1 AND state = 'draft';

-- name: GetReservation :one
SELECT * FROM reservations WHERE id = $1;

-- name: GetReservationForUpdate :one
SELECT * FROM reservations WHERE id = $1 FOR UPDATE;

-- name: SetReservationState :one
UPDATE reservations SET state = sqlc.arg(state)::text, version = version + 1, updated_at = now(),
    actual_check_in = COALESCE(sqlc.narg(actual_check_in)::date, actual_check_in),
    actual_check_out = COALESCE(sqlc.narg(actual_check_out)::date, actual_check_out)
WHERE id = sqlc.arg(id) RETURNING *;

-- name: RecordHistory :exec
INSERT INTO reservation_history (reservation_id, version, staff_id, reason, before_data, after_data)
VALUES (sqlc.arg(reservation_id), sqlc.arg(version), sqlc.arg(staff_id),
    sqlc.arg(reason), sqlc.arg(before_data), sqlc.arg(after_data));

-- name: ListHistory :many
SELECT h.version, h.reason, h.changed_at, s.login_id AS staff, h.before_data, h.after_data
FROM reservation_history h JOIN staff s ON s.id = h.staff_id
WHERE h.reservation_id = $1 ORDER BY h.version DESC;

-- name: ListReservations :many
SELECT id, reservation_no, booker_name, booker_kana, state, check_in, check_out, adults, children,
       COALESCE((SELECT string_agg(DISTINCT rr.room_type, '、') FROM reservation_rooms rr WHERE rr.reservation_id = reservations.id AND rr.room_type <> '' AND rr.removed_at IS NULL), '')::text AS room_type,
       (SELECT count(*) FROM reservation_rooms rr WHERE rr.reservation_id = reservations.id AND rr.removed_at IS NULL)::int AS room_count,
       parking, breakfast, dinner, updated_at, version, count(*) OVER() AS total
FROM reservations
WHERE (sqlc.narg(state)::text IS NULL OR state = sqlc.narg(state))
AND (sqlc.narg(date_from)::date IS NULL OR check_in >= sqlc.narg(date_from))
AND (sqlc.narg(date_to)::date IS NULL OR check_in <= sqlc.narg(date_to))
AND (sqlc.arg(search)::text = '' OR reservation_no = sqlc.arg(search)
    OR strpos(lower(pg_catalog.normalize(booker_name,'NFKC')),lower(sqlc.arg(search))) > 0
    OR strpos(lower(pg_catalog.normalize(booker_kana,'NFKC')),lower(sqlc.arg(search))) > 0
    OR (sqlc.arg(digits)::text <> '' AND regexp_replace(pg_catalog.normalize(phone,'NFKC'),'[^0-9]','','g') = sqlc.arg(digits)))
ORDER BY CASE WHEN sqlc.arg(by_date)::boolean THEN check_in END ASC,
         CASE WHEN NOT sqlc.arg(by_date) THEN created_at END DESC, reservation_no
LIMIT 50 OFFSET sqlc.arg(page_offset);

-- name: ListGuests :many
SELECT g.id, g.name, g.kana, g.reservation_room_id
FROM reservation_guests g JOIN reservation_rooms rr ON rr.id = g.reservation_room_id
WHERE rr.reservation_id = $1 ORDER BY g.id;

-- name: DeleteGuests :exec
DELETE FROM reservation_guests g USING reservation_rooms rr WHERE rr.id = g.reservation_room_id AND rr.reservation_id = $1;

-- name: AddGuest :exec
INSERT INTO reservation_guests (reservation_room_id, name, kana) VALUES ($1, $2, $3);

-- name: ListReservationRooms :many
SELECT rr.id, rr.room_type, p.id AS stay_id, p.room_id, r.number, r.room_type AS assigned_type, r.capacity, p.starts_on, p.ends_on
FROM reservation_rooms rr
LEFT JOIN room_periods p ON p.reservation_room_id = rr.id AND p.kind = 'stay' AND p.released_at IS NULL
LEFT JOIN rooms r ON r.id = p.room_id
WHERE rr.reservation_id = $1 AND rr.removed_at IS NULL ORDER BY rr.id;

-- name: AddReservationRoom :exec
INSERT INTO reservation_rooms (reservation_id, room_type) VALUES ($1, $2);

-- name: SetReservationRoomType :execrows
UPDATE reservation_rooms SET room_type = sqlc.arg(room_type) WHERE id = sqlc.arg(id) AND reservation_id = sqlc.arg(reservation_id) AND removed_at IS NULL;

-- name: RemoveReservationRoom :execrows
UPDATE reservation_rooms SET removed_at = now() WHERE id = sqlc.arg(id) AND reservation_id = sqlc.arg(reservation_id) AND removed_at IS NULL;
