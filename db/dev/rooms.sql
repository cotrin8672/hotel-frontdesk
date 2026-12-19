-- Development only: do not mix samples into an existing room list.
BEGIN;
LOCK TABLE rooms IN SHARE ROW EXCLUSIVE MODE;
INSERT INTO room_types (name) SELECT unnest(ARRAY['和室','洋室ツイン','洋室シングル'])
WHERE NOT EXISTS (SELECT 1 FROM rooms) ON CONFLICT DO NOTHING;
INSERT INTO rooms (number, floor, room_type, capacity, area, beds, equipment)
SELECT * FROM (VALUES
  ('101','1F','和室',4,28,'布団4組','浴室'),
  ('102','1F','和室',3,24,'布団3組','シャワー'),
  ('201','2F','洋室ツイン',2,22,'シングル2台','浴室'),
  ('202','2F','洋室ツイン',2,22,'シングル2台','浴室'),
  ('203','2F','洋室シングル',1,15,'シングル1台','シャワー')
) AS demo WHERE NOT EXISTS (SELECT 1 FROM rooms);
COMMIT;
