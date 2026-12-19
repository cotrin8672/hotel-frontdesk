// Pure availability rules shared by the booking form and the room board.
// Periods include the check-in date and exclude the check-out date.
export type Stay = { no: string; room?: string; roomType: string; checkIn: string; checkOut: string; state: string };
export type RoomSlot = { no: string; type: string; blockedFrom?: string; blockedUntil?: string };

export const overlaps = (aFrom: string, aTo: string, bFrom: string, bTo: string) => aFrom < bTo && bFrom < aTo;

const holds = (s: Stay) => s.state !== "取消" && s.state !== "下書き";

/** Rooms that can take a stay for [from, to), optionally of one type, ignoring reservation `except`. */
export function freeRooms(rooms: RoomSlot[], stays: Stay[], from: string, to: string, type?: string, except?: string) {
  return rooms.filter(
    (r) =>
      (!type || r.type === type) &&
      !(r.blockedFrom && r.blockedUntil && overlaps(from, to, r.blockedFrom, r.blockedUntil)) &&
      !stays.some((s) => s.no !== except && s.room === r.no && holds(s) && overlaps(from, to, s.checkIn, s.checkOut)),
  );
}

/** Sellable count per room type: free rooms minus confirmed stays that still need a room of that type. */
export function remainingByType(rooms: RoomSlot[], stays: Stay[], from: string, to: string, except?: string) {
  const types = [...new Set(rooms.map((r) => r.type))];
  return types.map((type) => {
    const waiting = stays.filter((s) => s.no !== except && !s.room && s.roomType === type && holds(s) && overlaps(from, to, s.checkIn, s.checkOut)).length;
    return { type, left: Math.max(freeRooms(rooms, stays, from, to, type, except).length - waiting, 0) };
  });
}
