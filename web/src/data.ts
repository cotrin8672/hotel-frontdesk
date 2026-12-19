import { createStore, reconcile, unwrap } from "solid-js/store";
import { freeRooms, remainingByType } from "./availability.ts";

// All people, phone numbers and amounts are fictional mock data. State lives in memory only.
export const TODAY = "2026-12-12";
export const STAFF = "架空 一郎";

export type YesNo = "YES" | "NO" | "UNKNOWN";
export type State = "下書き" | "確定" | "宿泊中" | "宿泊完了" | "取消";
export type Source = "電話" | "メール" | "口述" | "手入力";

export type Payment = { id: string; amount: number; date: string; method: string; confirmed: boolean; voided?: boolean; receiptNo?: string; receiptTo?: string; voidedReceipts?: string[] };
export type Reservation = {
  no: string;
  name: string;
  kana: string;
  phone: string;
  email: string;
  checkIn: string;
  checkOut: string;
  adults: number;
  children: number;
  roomType: string;
  room?: string;
  arrival: string;
  parking: YesNo;
  breakfast: YesNo;
  dinner: YesNo;
  state: State;
  source: Source;
  notes: string;
  total: number;
  payments: Payment[];
  history: { at: string; who: string; what: string }[];
};

export type Room = { no: string; type: string; capacity: number; housekeeping: "清掃済" | "清掃待ち"; blockedFrom?: string; blockedUntil?: string; blockReason?: string };

export const ROOM_TYPES = [
  { type: "和室", rate: 15400 },
  { type: "洋室シングル", rate: 8800 },
  { type: "洋室ツイン", rate: 13200 },
  { type: "和洋室", rate: 19800 },
];

const r = (x: Partial<Reservation> & Pick<Reservation, "no" | "name" | "kana" | "checkIn" | "checkOut">): Reservation => ({
  phone: "", email: "", adults: 2, children: 0, roomType: "和室", arrival: "", parking: "UNKNOWN", breakfast: "UNKNOWN",
  dinner: "UNKNOWN", state: "確定", source: "電話", notes: "", total: 0, payments: [],
  history: [{ at: "12/01 10:00", who: STAFF, what: "予約を作成" }], ...x,
});

export const [db, setDb] = createStore({
  reservations: [
    r({ no: "R-20261212-001", name: "山田 太郎", kana: "ヤマダ タロウ", phone: "090-0000-0001", checkIn: "2026-12-12", checkOut: "2026-12-14", room: "201", arrival: "21:00", parking: "YES", breakfast: "YES", dinner: "NO", notes: "到着が遅れる場合は電話あり", total: 36300,
      payments: [{ id: "P-001", amount: 30800, date: "2026-12-12", method: "現金", confirmed: true }, { id: "P-002", amount: 5500, date: "2026-12-12", method: "QR決済", confirmed: false }] }),
    r({ no: "R-20261212-002", name: "小林 直樹", kana: "コバヤシ ナオキ", phone: "080-0000-0011", checkIn: "2026-12-12", checkOut: "2026-12-13", adults: 1, roomType: "洋室シングル", room: "206", arrival: "15:30", parking: "NO", breakfast: "YES", dinner: "NO", source: "メール", total: 9900 }),
    r({ no: "R-20261212-003", name: "森 由紀", kana: "モリ ユキ", phone: "090-0000-0013", checkIn: "2026-12-12", checkOut: "2026-12-13", roomType: "洋室ツイン", arrival: "18:00", parking: "UNKNOWN", breakfast: "YES", dinner: "NO", total: 13200 }),
    r({ no: "R-20261210-004", name: "佐藤 花子", kana: "サトウ ハナコ", phone: "080-0000-0002", checkIn: "2026-12-10", checkOut: "2026-12-13", adults: 1, children: 1, roomType: "洋室ツイン", room: "203", parking: "NO", breakfast: "YES", dinner: "YES", state: "宿泊中", total: 46200,
      payments: [{ id: "P-004", amount: 46200, date: "2026-12-10", method: "現金", confirmed: true }] }),
    r({ no: "R-20261209-002", name: "鈴木 一郎", kana: "スズキ イチロウ", phone: "070-0000-0003", checkIn: "2026-12-09", checkOut: "2026-12-12", room: "202", parking: "YES", breakfast: "YES", dinner: "YES", state: "宿泊中", total: 58300,
      payments: [{ id: "P-003", amount: 52800, date: "2026-12-09", method: "クレジット（端末）", confirmed: true }] }),
    r({ no: "R-20261213-001", name: "高橋 美咲", kana: "タカハシ ミサキ", phone: "090-0000-0004", checkIn: "2026-12-13", checkOut: "2026-12-15", children: 2, roomType: "和洋室", room: "301", breakfast: "YES", source: "メール", total: 39600 }),
    r({ no: "R-20261214-002", name: "伊藤 さくら", kana: "イトウ サクラ", phone: "080-0000-0006", checkIn: "2026-12-14", checkOut: "2026-12-17", roomType: "洋室ツイン", room: "204", parking: "NO", breakfast: "YES", dinner: "NO", total: 39600 }),
    r({ no: "R-20261215-003", name: "田中 健", kana: "タナカ ケン", checkIn: "2026-12-15", checkOut: "2026-12-16", adults: 1, roomType: "洋室シングル", state: "下書き", source: "口述", notes: "連絡先を折り返し確認", total: 8800 }),
    r({ no: "R-20261205-001", name: "渡辺 誠", kana: "ワタナベ マコト", phone: "070-0000-0007", checkIn: "2026-12-05", checkOut: "2026-12-07", adults: 3, roomType: "和洋室", room: "302", parking: "YES", breakfast: "YES", dinner: "YES", state: "宿泊完了", total: 39600,
      payments: [{ id: "P-000", amount: 39600, date: "2026-12-07", method: "現金", confirmed: true, receiptNo: "R-2026-00040" }] }),
    r({ no: "R-20261211-005", name: "中村 結衣", kana: "ナカムラ ユイ", phone: "090-0000-0008", checkIn: "2026-12-20", checkOut: "2026-12-22", breakfast: "NO", dinner: "NO", state: "取消", notes: "取消理由：日程変更" }),
  ] as Reservation[],
  rooms: [
    { no: "201", type: "和室", capacity: 4, housekeeping: "清掃済" },
    { no: "202", type: "和室", capacity: 4, housekeeping: "清掃済" },
    { no: "203", type: "洋室ツイン", capacity: 2, housekeeping: "清掃済" },
    { no: "204", type: "洋室ツイン", capacity: 2, housekeeping: "清掃済" },
    { no: "205", type: "洋室シングル", capacity: 1, housekeeping: "清掃済", blockedFrom: "2026-12-11", blockedUntil: "2026-12-16", blockReason: "空調修理" },
    { no: "206", type: "洋室シングル", capacity: 1, housekeeping: "清掃待ち" },
    { no: "207", type: "洋室ツイン", capacity: 2, housekeeping: "清掃済" },
    { no: "301", type: "和洋室", capacity: 5, housekeeping: "清掃済" },
    { no: "302", type: "和洋室", capacity: 5, housekeeping: "清掃済" },
  ] as Room[],
});

export const find = (no: string) => db.reservations.find((x) => x.no === no);
export const room = (no?: string) => db.rooms.find((x) => x.no === no);
export const live = (r: Reservation) => r.payments.filter((p) => p.confirmed && !p.voided);
export const paid = (r: Reservation) => live(r).reduce((s, p) => s + p.amount, 0);
export const balance = (r: Reservation) => r.total - paid(r);
export const free = (from: string, to: string, type?: string, except?: string) => freeRooms(db.rooms, db.reservations, from, to, type, except);
export const remaining = (from: string, to: string, except?: string) => remainingByType(db.rooms, db.reservations, from, to, except);
export const capacityOf = (type: string) => Math.max(0, ...db.rooms.filter((r) => r.type === type).map((r) => r.capacity));

// Transition rules live here once; screens show the message and the actions refuse when it is non-empty.
export const checkInBlocker = (r: Reservation) =>
  r.state !== "確定" ? "確定済みの予約だけチェックインできます"
  : !r.room ? "部屋を割り当ててください"
  : room(r.room)?.housekeeping === "清掃待ち" ? `${r.room}号室が清掃待ちです`
  : r.checkIn > TODAY ? "到着日より前です" : "";
export const checkOutBlocker = (r: Reservation) =>
  r.state !== "宿泊中" ? "宿泊中の予約だけチェックアウトできます" : balance(r) > 0 ? `未収 ${yen(balance(r))} を精算してください` : "";
export const confirmBlocker = (r: Reservation) =>
  r.state !== "下書き" ? "下書きではありません"
  : !r.name ? "氏名がありません"
  : !r.phone && !r.email ? "電話かメールが必要です"
  : nights(r.checkIn, r.checkOut) < 1 ? "日程が正しくありません"
  : r.adults < 1 ? "大人1名以上が必要です"
  : r.adults + r.children > capacityOf(r.roomType) ? `${r.roomType}の定員を超えています`
  : (remaining(r.checkIn, r.checkOut, r.no).find((x) => x.type === r.roomType)?.left ?? 0) < 1 ? `${r.roomType}は満室です` : "";
export const assignBlocker = (r: Reservation, roomNo: string) =>
  r.state !== "確定" ? "部屋は確定済みの予約にだけ割り当てられます"
  : !free(r.checkIn, r.checkOut, r.roomType, r.no).some((x) => x.no === roomNo) ? `${roomNo}号室はこの日程で空いていません` : "";
export const paymentBlocker = (r: Reservation, amount: number) =>
  !(amount >= 1) ? "1円以上の金額を入力してください" : amount > balance(r) ? `未収額（${yen(Math.max(balance(r), 0))}）を超えています` : "";

const stamp = () => "12/12 " + new Date().toTimeString().slice(0, 5);
const log = (no: string, what: string) => setDb("reservations", (x) => x.no === no, "history", (h) => [{ at: stamp(), who: STAFF, what }, ...h]);
const setState = (no: string, state: State) => setDb("reservations", (x) => x.no === no, "state", state);

// Every change bumps the version. An undo works only while nothing else has changed since,
// so undoing one action can never silently revert a later payment or receipt.
let version = 0;
export type Undo = () => boolean;
export function undoable(change: () => void): Undo {
  const snapshot = structuredClone(unwrap(db));
  change();
  const mine = ++version;
  return () => {
    if (version !== mine) return false;
    setDb(reconcile(snapshot));
    version++;
    return true;
  };
}
const guarded = (blocker: string, change: () => void) => (blocker ? undefined : undoable(change));

export const checkIn = (no: string) => guarded(checkInBlocker(find(no)!), () => {
  setState(no, "宿泊中");
  log(no, "チェックイン");
});

export const checkOut = (no: string) => guarded(checkOutBlocker(find(no)!), () => {
  const roomNo = find(no)?.room;
  setState(no, "宿泊完了");
  if (roomNo) setDb("rooms", (x) => x.no === roomNo, "housekeeping", "清掃待ち");
  log(no, "チェックアウト");
});

export const confirmDraft = (no: string) => guarded(confirmBlocker(find(no)!), () => {
  setState(no, "確定");
  log(no, "下書きを確定");
});

export const cancelBlocker = (r: Reservation, reason: string) =>
  !["下書き", "確定"].includes(r.state) ? "宿泊中・宿泊完了の予約は取り消せません" : !reason.trim() ? "取消理由を入力してください" : "";
export const cancelReservation = (no: string, reason: string) => guarded(cancelBlocker(find(no)!, reason), () => {
  setState(no, "取消");
  log(no, `予約を取消（理由：${reason.trim()}）`);
});

export const markCleaned = (roomNo: string) =>
  guarded(room(roomNo)?.housekeeping !== "清掃待ち" ? "清掃待ちではありません" : "", () => setDb("rooms", (x) => x.no === roomNo, "housekeeping", "清掃済"));

export const assignRoom = (no: string, roomNo: string) => guarded(assignBlocker(find(no)!, roomNo), () => {
  const before = find(no)?.room;
  setDb("reservations", (x) => x.no === no, "room", roomNo);
  log(no, before ? `部屋を${before}から${roomNo}に変更` : `${roomNo}号室を割当`);
});

let paymentSeq = 10;
export const addPayment = (no: string, amount: number, method: string) => guarded(paymentBlocker(find(no)!, amount), () => {
  setDb("reservations", (x) => x.no === no, "payments", (ps) => [...ps, { id: `P-${String(paymentSeq++).padStart(3, "0")}`, amount, date: TODAY, method, confirmed: true }]);
  log(no, `入金 ${yen(amount)}（${method}）を記録`);
});

export const confirmPayment = (no: string, id: string) => {
  const r = find(no)!;
  const p = r.payments.find((x) => x.id === id);
  return guarded(!p || p.confirmed ? "確認待ちの入金ではありません" : p.amount > balance(r) ? `未収額（${yen(Math.max(balance(r), 0))}）を超えています` : "", () => {
    setDb("reservations", (x) => x.no === no, "payments", (x) => x.id === id, "confirmed", true);
    log(no, `入金 ${yen(p!.amount)}（${id}）を確認`);
  });
};

export const voidPayment = (no: string, id: string, reason: string) => {
  const p = find(no)?.payments.find((x) => x.id === id);
  return guarded(!p || p.voided ? "取り消せる入金ではありません" : p.receiptNo ? "領収書を発行済みです。先に領収書を失効させてください" : !reason.trim() ? "取消理由を入力してください" : "", () => {
    setDb("reservations", (x) => x.no === no, "payments", (x) => x.id === id, "voided", true);
    log(no, `入金 ${yen(p!.amount)}（${id}）を取消（理由：${reason.trim()}）`);
  });
};

let receiptSeq = 41;
export const issueReceipt = (no: string, paymentId: string, to: string) => {
  const p = find(no)?.payments.find((x) => x.id === paymentId);
  if (!p || !p.confirmed || p.voided || p.receiptNo || !to.trim()) return p?.receiptNo;
  const receiptNo = `R-2026-${String(receiptSeq++).padStart(5, "0")}`;
  setDb("reservations", (x) => x.no === no, "payments", (x) => x.id === paymentId, { receiptNo, receiptTo: to.trim() });
  log(no, `領収書 ${receiptNo}（宛名：${to.trim()}）を発行`);
  version++;
  return receiptNo;
};

/** Correction: the issued number is voided and kept on record; the next issue gets a new number. */
export const voidReceipt = (no: string, paymentId: string, reason: string) => {
  const p = find(no)?.payments.find((x) => x.id === paymentId);
  if (!p?.receiptNo || !reason.trim()) return false;
  setDb("reservations", (x) => x.no === no, "payments", (x) => x.id === paymentId, { receiptNo: undefined, voidedReceipts: [...(p.voidedReceipts ?? []), p.receiptNo] });
  log(no, `領収書 ${p.receiptNo} を失効（理由：${reason.trim()}）`);
  version++;
  return true;
};

let newSeq = 101;
export const nextNo = () => `R-20261212-${String(newSeq++).padStart(3, "0")}`;
export const saveReservation = (data: Reservation, note: string) => {
  if (find(data.no)) setDb("reservations", (x) => x.no === data.no, data);
  else setDb("reservations", (list) => [...list, { ...data, history: [] }]);
  log(data.no, note);
  version++;
};

export const yesNo = (v: YesNo) => ({ YES: "あり", NO: "なし", UNKNOWN: "未確認" })[v];
const valid = (d: string) => /^\d{4}-\d{2}-\d{2}$/.test(d) && !Number.isNaN(Date.parse(d));
/** Nights between two dates; 0 when either date is missing or invalid. */
export const nights = (a: string, b: string) => (valid(a) && valid(b) ? Math.max(Math.round((Date.parse(b) - Date.parse(a)) / 86_400_000), 0) : 0);
export const md = (d: string) => (valid(d) ? `${Number(d.slice(5, 7))}/${Number(d.slice(8, 10))}` : "—");
export const weekday = (d: string) => (valid(d) ? "日月火水木金土"[new Date(d).getUTCDay()] : "");
/** Returns "" for an invalid start date instead of throwing. */
export const addDays = (d: string, n: number) => (valid(d) ? new Date(Date.parse(d) + n * 86_400_000).toISOString().slice(0, 10) : "");
export const yen = (n: number) => `¥${(Number.isFinite(n) ? n : 0).toLocaleString("ja-JP")}`;

// Intake samples awaiting review. The mock does not call any AI service.
export type FieldKey = "name" | "kana" | "phone" | "checkIn" | "checkOut" | "adults" | "roomType" | "arrival" | "parking" | "breakfast" | "dinner" | "notes";
export type Candidate = { key: FieldKey; value: string; evidence: string };
export type Intake = { id: string; kind: "口述" | "メール"; received: string; from: string; summary: string; body: string; match?: string; candidates: Candidate[]; warnings: string[] };

export const [inbox, setInbox] = createStore<{ items: Intake[] }>({
  items: [
    {
      id: "IN-0012", kind: "メール", received: "09:20", from: "takahashi@example.com", summary: "到着時刻と夕食の追加", match: "R-20261213-001",
      body: "件名：Re: ご予約の確認（R-20261213-001）\n\n高橋です。到着は18時ごろになります。\n夕食を2名分お願いできますか。子どもはそばアレルギーがあります。\nカード番号は ●●●● ●●●● ●●●● ●●●● です。",
      candidates: [
        { key: "arrival", value: "18:00", evidence: "到着は18時ごろ" },
        { key: "dinner", value: "YES", evidence: "夕食を2名分お願い" },
        { key: "notes", value: "夕食2名。子どもそばアレルギー", evidence: "子どもはそばアレルギー" },
      ],
      warnings: ["カード番号らしき文字列は伏字にし、候補から除外しました", "駐車場・朝食は言及がないため変更しません"],
    },
    {
      id: "IN-0013", kind: "口述", received: "10:05", from: STAFF, summary: "新規 大人1名 12/18〜1泊",
      body: "キムラアヤ様、12月18日から1泊、大人1名、洋室シングル。電話は090-0000-0012。駐車場あり、朝食は不要、夕食は未定。",
      candidates: [
        { key: "kana", value: "キムラ アヤ", evidence: "キムラアヤ様" },
        { key: "phone", value: "090-0000-0012", evidence: "090-0000-0012" },
        { key: "checkIn", value: "2026-12-18", evidence: "12月18日から" },
        { key: "checkOut", value: "2026-12-19", evidence: "1泊" },
        { key: "adults", value: "1", evidence: "大人1名" },
        { key: "roomType", value: "洋室シングル", evidence: "洋室シングル" },
        { key: "parking", value: "YES", evidence: "駐車場あり" },
        { key: "breakfast", value: "NO", evidence: "朝食は不要" },
      ],
      warnings: ["氏名の漢字は聞き取れないため空欄です", "夕食は「未定」のため未確認のままです"],
    },
  ],
});
/** Removes an intake from the queue; the returned function puts it back in its original position. */
export const resolveIntake = (id: string): Undo => {
  const index = inbox.items.findIndex((x) => x.id === id);
  const item = structuredClone(unwrap(inbox.items[index]));
  setInbox("items", (xs) => xs.filter((x) => x.id !== id));
  return () => {
    if (inbox.items.some((x) => x.id === id)) return false;
    setInbox("items", (xs) => [...xs.slice(0, index), item, ...xs.slice(index)]);
    return true;
  };
};
