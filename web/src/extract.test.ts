import assert from "node:assert/strict";
import { test } from "node:test";
import { extract } from "./extract.ts";

const today = "2026-12-12";

test("dictation fills dates, party, room and services", () => {
  const x = extract("キムラアヤ様、12月18日から1泊、大人1名、洋室シングル。電話は090-0000-0012。駐車場あり、朝食は不要、夕食は未定。到着は21時頃", { today });
  assert.deepEqual(x.values, {
    checkIn: "2026-12-18", checkOut: "2026-12-19", adults: "1", roomType: "洋室シングル", phone: "090-0000-0012",
    arrival: "21:00", parking: "YES", breakfast: "NO", dinner: "UNKNOWN", kana: "キムラアヤ",
  });
  assert.equal(x.evidence.breakfast, "朝食は不要");
});

test("card numbers are masked and never become a phone number", () => {
  const x = extract("カード番号は 4111 1111 1111 1111 です。12/24〜12/25 ツインで2名", { today });
  assert.equal(x.values.phone, undefined);
  assert.ok(!x.text.includes("4111"));
  assert.equal(x.warnings.length, 1);
  assert.deepEqual([x.values.checkIn, x.values.checkOut, x.values.roomType, x.values.adults], ["2026-12-24", "2026-12-25", "洋室ツイン", "2"]);
});

test("follow-up messages use the current check-in and past dates roll to next year", () => {
  assert.equal(extract("やっぱり3泊で", { today, checkIn: "2026-12-20" }).values.checkOut, "2026-12-23");
  assert.equal(extract("1月5日から", { today }).values.checkIn, "2027-01-05");
  assert.equal(extract("ツインを2名で。子どもがそばアレルギー", { today }).values.adults, "2");
  assert.deepEqual(extract("佐藤次郎（サトウ ジロウ）、子ども1名、朝食も2名分お願い", { today }).values, {
    name: "佐藤次郎", kana: "サトウ ジロウ", children: "1", breakfast: "YES",
  });
});
