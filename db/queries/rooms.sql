-- name: AddRoomType :exec
INSERT INTO room_types (name) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: AddRoom :exec
INSERT INTO rooms (number, floor, room_type, capacity, area, beds, equipment, available_from, available_until, created_by)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10);

-- name: RoomWeek :many
SELECT r.id, r.number, r.floor, r.room_type, r.capacity, r.area, r.beds, r.equipment,
       r.available_from, r.available_until,
       p.id AS block_id, p.kind,
       -- Show by the dates actually stayed.
       GREATEST(p.starts_on, res.actual_check_in)::date AS starts_on,
       CASE WHEN p.released_at IS NOT NULL
            THEN GREATEST((p.vacated_at AT TIME ZONE 'Asia/Tokyo')::date,
                  GREATEST(p.starts_on, res.actual_check_in) + 1)
            ELSE p.ends_on END::date AS ends_on,
       p.reason,
       res.booker_name, res.reservation_no, res.state AS reservation_state,
       EXISTS (SELECT 1 FROM room_periods c WHERE c.room_id = r.id AND c.vacated_at IS NOT NULL AND c.cleaned_at IS NULL) AS needs_cleaning,
       (p.released_at IS NOT NULL)::boolean AS past,
       COALESCE((SELECT string_agg(g.name, '、' ORDER BY g.id) FROM reservation_guests g
                 WHERE g.reservation_room_id = p.reservation_room_id), '')::text AS guests
FROM rooms r LEFT JOIN room_periods p ON p.room_id=r.id AND (
    (p.released_at IS NULL
      AND GREATEST(p.starts_on, (SELECT s.actual_check_in FROM reservations s WHERE s.id = p.reservation_id)) < sqlc.arg(week_start)::date + 7
      AND (p.ends_on > sqlc.arg(week_start)::date
        -- guests past their departure date who have not checked out still occupy the room
        OR EXISTS (SELECT 1 FROM reservations s WHERE s.id = p.reservation_id AND s.state = 'staying')))
    OR (p.kind = 'stay' AND p.released_at IS NOT NULL AND p.vacated_at IS NOT NULL
      AND GREATEST((p.vacated_at AT TIME ZONE 'Asia/Tokyo')::date,
            GREATEST(p.starts_on, (SELECT s.actual_check_in FROM reservations s WHERE s.id = p.reservation_id)) + 1) > sqlc.arg(week_start)::date
      AND GREATEST(p.starts_on, (SELECT s.actual_check_in FROM reservations s WHERE s.id = p.reservation_id)) < sqlc.arg(week_start)::date + 7)
  )
LEFT JOIN reservations res ON res.id=p.reservation_id
ORDER BY length(r.number), r.number, p.starts_on, (p.released_at IS NOT NULL);

-- name: BlockRoom :execrows
INSERT INTO room_periods (room_id, starts_on, ends_on, reason, created_by)
SELECT r.id, sqlc.arg(starts_on)::date, sqlc.arg(ends_on)::date,
       sqlc.arg(reason)::text, sqlc.arg(actor)::bigint
FROM rooms r WHERE r.id=sqlc.arg(room_id)
  AND (r.available_from IS NULL OR r.available_from <= sqlc.arg(starts_on)::date)
  AND (r.available_until IS NULL OR r.available_until >= sqlc.arg(ends_on)::date);

-- name: ReleaseRoom :execrows
UPDATE room_periods SET released_at=now(), released_by=sqlc.arg(actor)::bigint
WHERE id=sqlc.arg(id) AND kind='block' AND released_at IS NULL;

-- name: GetRoom :one
SELECT * FROM rooms WHERE id = $1;

-- name: AvailableRooms :many
SELECT r.* FROM rooms r
WHERE (sqlc.arg(room_type)::text = '' OR r.room_type = sqlc.arg(room_type))
  AND r.capacity >= sqlc.arg(party_size)
  AND (r.available_from IS NULL OR r.available_from <= sqlc.arg(starts_on)::date)
  AND (r.available_until IS NULL OR r.available_until >= sqlc.arg(ends_on)::date)
  AND NOT EXISTS (
    SELECT 1 FROM room_periods p WHERE p.room_id = r.id AND p.released_at IS NULL
      AND daterange(p.starts_on, p.ends_on, '[)') && daterange(sqlc.arg(starts_on)::date, sqlc.arg(ends_on)::date, '[)')
  )
ORDER BY length(r.number), r.number;

-- name: StayRoom :one
INSERT INTO room_periods (room_id, kind, reservation_id, reservation_room_id, starts_on, ends_on, reason, created_by)
VALUES ($1, 'stay', $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: ReleaseReservationStays :execrows
UPDATE room_periods SET released_at = now(), released_by = sqlc.arg(actor)::bigint,
    vacated_at = CASE WHEN sqlc.arg(vacated)::boolean THEN now() END
WHERE reservation_id = $1 AND kind = 'stay' AND released_at IS NULL;

-- name: ExchangeStay :execrows
UPDATE room_periods
SET ends_on = CASE WHEN sqlc.arg(effective)::date > starts_on THEN sqlc.arg(effective)::date ELSE ends_on END,
    released_at = now(), released_by = sqlc.arg(actor)::bigint,
    vacated_at = CASE WHEN sqlc.arg(vacated)::boolean THEN now() END
WHERE id = sqlc.arg(id) AND released_at IS NULL;

-- Serializes entry decisions for one room (lock order: reservation, stay period, room).
-- name: LockRoom :one
SELECT id FROM rooms WHERE id = $1 FOR UPDATE;

-- Entry needs the room cleaned and no other guest still checked in (e.g. staying past their departure date).
-- name: RoomEntryBlocked :one
SELECT EXISTS (
    SELECT 1 FROM room_periods p LEFT JOIN reservations res ON res.id = p.reservation_id
    WHERE p.room_id = sqlc.arg(room_id) AND p.kind = 'stay'
      AND ((p.vacated_at IS NOT NULL AND p.cleaned_at IS NULL)
        OR (p.released_at IS NULL AND res.state = 'staying' AND p.reservation_id <> sqlc.arg(reservation_id)))
)::boolean;

-- name: MarkRoomCleaned :execrows
UPDATE room_periods SET cleaned_at = now(), cleaned_by = sqlc.arg(actor)::bigint
WHERE room_id = sqlc.arg(room_id) AND vacated_at IS NOT NULL AND cleaned_at IS NULL;

-- name: SetStayPeriod :execrows
UPDATE room_periods SET starts_on = sqlc.arg(starts_on), ends_on = sqlc.arg(ends_on) WHERE id = sqlc.arg(id) AND kind = 'stay' AND released_at IS NULL;

-- name: ReleaseStay :execrows
UPDATE room_periods SET released_at = now(), released_by = sqlc.arg(actor)::bigint WHERE id = sqlc.arg(id) AND kind = 'stay' AND released_at IS NULL;
