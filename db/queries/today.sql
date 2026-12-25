-- name: TodayReservations :many
SELECT r.id, r.reservation_no, r.booker_name, r.booker_kana, r.state, r.check_in, r.check_out,
  r.adults, r.children, r.arrival_time, r.parking, r.breakfast, r.dinner, r.version, r.charge,
  COALESCE((SELECT sum(p.amount) FROM payments p WHERE p.reservation_id = r.id
    AND p.confirmed_at IS NOT NULL AND p.voided_at IS NULL), 0)::bigint AS paid,
  COALESCE(a.numbers,'')::text AS rooms,
  COALESCE(a.types,'')::text AS room_type,
  COALESCE(a.guests_missing,true)::boolean AS guests_missing,
  COALESCE(a.cleaning,'')::text AS cleaning,
  COALESCE(a.occupied,'')::text AS occupied
FROM reservations r LEFT JOIN LATERAL (
  SELECT
    string_agg(m.number, '・' ORDER BY rr.id) AS numbers,
    string_agg(DISTINCT m.room_type, '、') AS types,
    bool_or(NOT EXISTS (SELECT 1 FROM reservation_guests g WHERE g.reservation_room_id = rr.id)) AS guests_missing,
    string_agg(m.number, '・' ORDER BY rr.id) FILTER (
      WHERE EXISTS (SELECT 1 FROM room_periods c WHERE c.room_id = m.id AND c.vacated_at IS NOT NULL AND c.cleaned_at IS NULL)
    ) AS cleaning,
    string_agg(m.number, '・' ORDER BY rr.id) FILTER (
      WHERE EXISTS (
        SELECT 1 FROM room_periods o JOIN reservations orr ON orr.id = o.reservation_id
        WHERE o.room_id = m.id AND o.kind = 'stay' AND o.released_at IS NULL
          AND orr.state = 'staying' AND orr.id <> r.id
      )
    ) AS occupied
  FROM reservation_rooms rr
  JOIN room_periods p ON p.reservation_room_id = rr.id AND p.kind = 'stay' AND p.released_at IS NULL
  JOIN rooms m ON m.id = p.room_id
  WHERE rr.reservation_id = r.id AND rr.removed_at IS NULL
) a ON true
WHERE (r.state = 'confirmed' AND r.check_in <= sqlc.arg(today)::date) OR r.state = 'staying'
ORDER BY (r.arrival_time = ''), r.arrival_time, r.reservation_no;

-- name: TodayCounts :one
SELECT
  (SELECT count(*) FROM reservations WHERE actual_check_in = sqlc.arg(today)::date)::int AS arrived,
  (SELECT count(*) FROM reservations WHERE state = 'completed' AND actual_check_out = sqlc.arg(today)::date)::int AS departed,
  (SELECT count(*) FROM rooms r
   WHERE (r.available_from IS NULL OR r.available_from <= sqlc.arg(today)::date)
     AND (r.available_until IS NULL OR r.available_until > sqlc.arg(today)::date)
     AND NOT EXISTS (
       SELECT 1 FROM room_periods p WHERE p.room_id = r.id AND p.released_at IS NULL
         AND p.starts_on <= sqlc.arg(today)::date AND p.ends_on > sqlc.arg(today)::date
     )
     AND NOT EXISTS (
       SELECT 1 FROM room_periods p JOIN reservations s ON s.id = p.reservation_id
       WHERE p.room_id = r.id AND p.kind = 'stay' AND p.released_at IS NULL
         AND s.state = 'staying' AND p.ends_on <= sqlc.arg(today)::date
     )
  )::int AS vacant;

-- name: TodayCleaning :many
SELECT r.id, r.number, r.room_type,
  COALESCE(n.booker_name, '')::text AS booker_name,
  COALESCE(n.arrival_time, '')::text AS arrival_time
FROM rooms r
LEFT JOIN LATERAL (
  SELECT res.booker_name, res.arrival_time
  FROM room_periods p JOIN reservations res ON res.id = p.reservation_id
  WHERE p.room_id = r.id AND p.released_at IS NULL
    AND res.state = 'confirmed' AND res.check_in <= sqlc.arg(today)::date
    AND p.ends_on > sqlc.arg(today)::date
  ORDER BY res.check_in, res.arrival_time, res.reservation_no
  LIMIT 1
) n ON true
WHERE EXISTS (
  SELECT 1 FROM room_periods c WHERE c.room_id = r.id AND c.vacated_at IS NOT NULL AND c.cleaned_at IS NULL
)
ORDER BY length(r.number), r.number;
