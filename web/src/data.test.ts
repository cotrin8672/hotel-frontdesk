import assert from "node:assert/strict";
import { test } from "node:test";
import { addDays, addPayment, assignRoom, balance, checkIn, checkOut, find, issueReceipt, markCleaned, nights } from "./data.ts";

// One scenario on the shared mock store; steps depend on each other, so they run in order inside a single test.
test("transition guards and undo never lose later work", () => {
  assert.equal(nights("", "2026-12-13"), 0);
  assert.equal(addDays("", 1), "");

  // 206 is dirty, so checking 小林 in is refused until it is cleaned.
  assert.equal(checkIn("R-20261212-002"), undefined);
  assert.ok(markCleaned("206"));
  const undoCheckIn = checkIn("R-20261212-002");
  assert.ok(undoCheckIn);
  assert.equal(find("R-20261212-002")!.state, "宿泊中");
  assert.equal(checkIn("R-20261212-002"), undefined, "second check-in is refused");

  // A later payment and receipt invalidate the earlier undo instead of being rolled back with it.
  const yamada = "R-20261212-001";
  assert.equal(addPayment(yamada, balance(find(yamada)!) + 1, "現金"), undefined, "overpayment is refused");
  assert.ok(addPayment(yamada, balance(find(yamada)!), "現金"));
  assert.ok(issueReceipt(yamada, "P-001", "山田 太郎"));
  assert.equal(undoCheckIn!(), false);
  assert.equal(find("R-20261212-002")!.state, "宿泊中");
  assert.ok(find(yamada)!.payments.find((p) => p.id === "P-001")!.receiptNo);

  // Check-out is refused while money is outstanding; a stay cannot be put in an occupied room.
  assert.equal(checkOut("R-20261209-002"), undefined);
  assert.equal(assignRoom("R-20261212-003", "203"), undefined);
  const undoAssign = assignRoom("R-20261212-003", "207");
  assert.ok(undoAssign);
  assert.equal(undoAssign!(), true);
  assert.equal(find("R-20261212-003")!.room, undefined);
});
