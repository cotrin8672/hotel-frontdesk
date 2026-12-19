import assert from "node:assert/strict";
import { test } from "node:test";
import { freeRooms, remainingByType, type RoomSlot, type Stay } from "./availability.ts";

const rooms: RoomSlot[] = [
  { no: "201", type: "和室" },
  { no: "202", type: "和室" },
  { no: "205", type: "シングル", blockedFrom: "2026-12-11", blockedUntil: "2026-12-16" },
];
const stay = (x: Partial<Stay>): Stay => ({ no: "R1", roomType: "和室", checkIn: "2026-12-12", checkOut: "2026-12-14", state: "確定", ...x });

test("check-out day can be the next check-in day", () => {
  const stays = [stay({ room: "201" })];
  assert.deepEqual(freeRooms(rooms, stays, "2026-12-14", "2026-12-15", "和室").map((r) => r.no), ["201", "202"]);
  assert.deepEqual(freeRooms(rooms, stays, "2026-12-13", "2026-12-15", "和室").map((r) => r.no), ["202"]);
});

test("cancelled and draft stays do not hold a room; the edited reservation is ignored", () => {
  const stays = [stay({ room: "201", state: "取消" }), stay({ no: "R2", room: "202", state: "下書き" }), stay({ no: "R3", room: "201" })];
  assert.equal(freeRooms(rooms, stays, "2026-12-12", "2026-12-13", "和室", "R3").length, 2);
});

test("blocked rooms are unavailable only inside the block", () => {
  assert.equal(freeRooms(rooms, [], "2026-12-15", "2026-12-16", "シングル").length, 0);
  assert.equal(freeRooms(rooms, [], "2026-12-16", "2026-12-17", "シングル").length, 1);
});

test("unassigned confirmed stays consume inventory of their type", () => {
  const stays = [stay({ room: "201" }), stay({ no: "R2" })];
  assert.deepEqual(remainingByType(rooms, stays, "2026-12-12", "2026-12-13"), [
    { type: "和室", left: 0 },
    { type: "シングル", left: 0 },
  ]);
});
