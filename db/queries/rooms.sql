-- name: AddRoomType :exec
INSERT INTO room_types (name) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: AddRoom :exec
INSERT INTO rooms (number, floor, room_type, capacity, area, beds, equipment, available_from, available_until, created_by)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10);

-- name: RoomWeek :many
SELECT r.id, r.number, r.floor, r.room_type, r.capacity, r.area, r.beds, r.equipment,
       r.available_from, r.available_until,
       p.id AS block_id, p.starts_on, p.ends_on, p.reason
FROM rooms r LEFT JOIN room_periods p ON p.room_id=r.id AND p.released_at IS NULL
    AND p.starts_on < sqlc.arg(week_start)::date + 7 AND p.ends_on > sqlc.arg(week_start)::date
ORDER BY length(r.number), r.number, p.starts_on;

-- name: BlockRoom :execrows
INSERT INTO room_periods (room_id, starts_on, ends_on, reason, created_by)
SELECT r.id, sqlc.arg(starts_on)::date, sqlc.arg(ends_on)::date,
       sqlc.arg(reason)::text, sqlc.arg(actor)::bigint
FROM rooms r WHERE r.id=sqlc.arg(room_id)
  AND (r.available_from IS NULL OR r.available_from <= sqlc.arg(starts_on)::date)
  AND (r.available_until IS NULL OR r.available_until >= sqlc.arg(ends_on)::date);

-- name: ReleaseRoom :execrows
UPDATE room_periods SET released_at=now(), released_by=sqlc.arg(actor)::bigint
WHERE id=sqlc.arg(id) AND released_at IS NULL;
