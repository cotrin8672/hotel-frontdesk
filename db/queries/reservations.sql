-- name: CreateDraft :one
WITH saved AS (
    INSERT INTO reservations (booker_name, booker_kana, phone, email, check_in, check_out, adults, children, notes,
        room_type, arrival_time, parking, breakfast, dinner, parking_count, breakfast_count, dinner_count)
    VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
    RETURNING *
), recorded AS (
    INSERT INTO reservation_history (reservation_id, version, staff_id, reason, after_data)
    SELECT saved.id, saved.version, sqlc.arg(staff_id)::bigint, '下書き作成', to_jsonb(saved) FROM saved
    RETURNING reservation_id
)
SELECT saved.* FROM saved JOIN recorded ON recorded.reservation_id = saved.id;

-- name: UpdateDraft :one
WITH previous AS (
    SELECT * FROM reservations r WHERE r.id = sqlc.arg(id) AND r.state = 'draft' AND r.version = sqlc.arg(version)
), saved AS (
    UPDATE reservations SET booker_name=$1, booker_kana=$2, phone=$3, email=$4, check_in=$5, check_out=$6,
        adults=$7, children=$8, notes=$9, room_type=$10, arrival_time=$11, parking=$12, breakfast=$13,
        dinner=$14, parking_count=$15, breakfast_count=$16, dinner_count=$17,
        version=reservations.version+1, updated_at=now()
    WHERE reservations.id=sqlc.arg(id) AND reservations.version=sqlc.arg(version) AND state='draft'
    RETURNING *
), recorded AS (
    INSERT INTO reservation_history (reservation_id, version, staff_id, reason, before_data, after_data)
    SELECT saved.id, saved.version, sqlc.arg(staff_id)::bigint, '下書き編集', to_jsonb(previous), to_jsonb(saved)
    FROM saved JOIN previous ON previous.id=saved.id
    RETURNING reservation_id
)
SELECT saved.* FROM saved JOIN recorded ON recorded.reservation_id=saved.id;

-- name: ListDrafts :many
SELECT id, reservation_no, booker_name, booker_kana, check_in, check_out, adults, children,
       room_type, parking, breakfast, dinner, updated_at, state, count(*) OVER() AS total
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

-- name: ListReservations :many
SELECT id, reservation_no, booker_name, booker_kana, state, check_in, check_out, adults, children,
       room_type, parking, breakfast, dinner, updated_at, version, count(*) OVER() AS total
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
SELECT id, name, kana FROM reservation_guests WHERE reservation_id = $1 ORDER BY id;

-- name: DeleteGuests :exec
DELETE FROM reservation_guests WHERE reservation_id = $1;

-- name: AddGuest :exec
INSERT INTO reservation_guests (reservation_id, name, kana) VALUES ($1, $2, $3);
