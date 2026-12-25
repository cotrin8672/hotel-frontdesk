import { createSignal, For, Show } from "solid-js";
import { createStore } from "solid-js/store";

const groups = [
  { title: "お客様", items: [
  ["booker_name", "予約者名（カナ可）", "text"], ["booker_kana", "フリガナ", "text"],
  ["phone", "電話", "tel"], ["email", "メール", "email"],
  ] },
  { title: "日程・人数", items: [
  ["check_in", "到着日", "date"], ["check_out", "出発日", "date"],
  ["adults", "大人", "number"], ["children", "子ども", "number"],
  ["arrival_time", "到着予定", "time"],
  ["charge_override", "宿泊料金（円・空欄なら料金表で計算）", "number"],
  ] },
  { title: "食事・駐車の希望", items: [
  ["parking", "駐車場", "choice"], ["parking_count", "駐車台数", "number"],
  ["breakfast", "朝食", "choice"], ["breakfast_count", "朝食人数", "number"],
  ["dinner", "夕食", "choice"], ["dinner_count", "夕食人数", "number"],
  ] },
  { title: "申し送り", items: [
  ["notes", "備考", "textarea"],
  ] },
] as const;
const fields = groups.map(group => group.items).flat();
type Key = typeof fields[number][0];
export type ReservationRoom = { id: number; room_type: string; stay_id: number | null; room_id: number | null; number: string | null; assigned_type: string | null; capacity: number | null; starts_on: string | null; ends_on: string | null };
export type Payment = { id: number; amount: number; paid_on: string; method: string; reference: string; confirmed: boolean; voided: boolean; void_reason: string; staff: string };
export type Document = { id: number; kind: "receipt" | "certificate"; number: string; payment_id: number | null; guest_id: number | null; recipient: string; issued_at: string; staff: string; voided: boolean; void_reason: string; replaces_id: number | null };
export type Draft = { id: string; reservation_no: string; version: number; state: string; missing: string[]; rooms: ReservationRoom[]; guests: { id: number; name: string; kana: string; reservation_room_id: number }[]; charge: number | null; payments: Payment[]; documents: Document[]; paid: number; balance: number | null } & Record<Key, string | number | null>;
export const choices: Record<string, string> = { UNKNOWN: "未確認", YES: "あり", NO: "なし" };
const display = (key: Key, value: string) => ["parking","breakfast","dinner"].includes(key) ? choices[value] : value || "未入力";

export function Detail(p: { draft: Draft }) {
  return <>
    <Show when={p.draft.missing.length > 0}>
      <p class="conflict">確定前の確認項目：{p.draft.missing.join("、")}</p>
    </Show>
    <div class="panels">
    <For each={groups}>{group => <article>
    <h3>{group.title}</h3>
    <dl class="grid">
    <For each={group.items}>{([key, label]) =>
      <div classList={{ wide: key === "notes" }}><dt>{key === "charge_override" ? "宿泊料金" : label}</dt><dd>{key === "charge_override"
        ? (p.draft.charge == null ? "未計算（料金表に無いか、手入力が必要です）"
          : `${p.draft.charge.toLocaleString("ja-JP")}円${p.draft.charge_override != null && String(p.draft.charge_override) !== "" ? "（手入力）" : ""}`)
        : display(key, String(p.draft[key] ?? ""))}</dd></div>}
    </For>
    <Show when={group.title === "日程・人数"}><For each={p.draft.rooms}>{(room, i) =>
      <div><dt>{p.draft.rooms.length > 1 ? `部屋${i() + 1} 希望部屋タイプ` : "希望部屋タイプ"}</dt><dd>{room.room_type || "未入力"}</dd></div>}
    </For></Show>
    </dl>
    </article>}</For>
    </div>
  </>;
}

export function DraftForm(p: {
  initial?: Draft; latest?: Draft; issues: Record<string,string>;
  save: (body: URLSearchParams) => void; reopen: (d: Draft) => void;
}) {
  const initialForm: Record<string,string> = Object.fromEntries(fields.map(([k,,t]) =>
    [k, String(p.initial?.[k] ?? (t === "choice" ? "UNKNOWN" : ""))]));
  const [form, set] = createStore<Record<string,string>>({ ...initialForm });
  type Room = { id?: number; room_id: number | null; number: string | null; room_type: string };
  const initialRooms = p.initial?.rooms.map(r => ({ id: r.id, room_id: r.room_id, number: r.number, room_type: r.room_type }));
  const [rooms, setRooms] = createStore<Room[]>(initialRooms?.length ? initialRooms : [{ room_id: null, number: null, room_type: "" }]);
  const [reviewed, setReviewed] = createSignal(0);
  const [reason, setReason] = createSignal("");
  const stayingEditable = new Set<string>(["check_out", "charge_override", "parking", "parking_count", "breakfast", "breakfast_count", "dinner", "dinner_count", "notes"]);
  const state = () => (p.latest ?? p.initial)?.state ?? "draft";
  const overrideNotice = () => {
    if (!["confirmed", "staying"].includes(state())) return false;
    if (!form.charge_override) return false;
    const changed = (["check_in", "check_out", "adults", "children"] as const).some(k => form[k] !== initialForm[k]);
    const origRooms = initialRooms?.length ? initialRooms : [{ room_type: "" }];
    const roomsChanged = rooms.length !== origRooms.length ||
      rooms.some((r, i) => r.room_type !== origRooms[i].room_type);
    return changed || roomsChanged;
  };
  const editable = () => !p.latest || ["draft", "confirmed", "staying"].includes(p.latest.state);
  const locked = (key: Key) => state() === "staying" && !stayingEditable.has(key);
  function change(key: Key, el: HTMLSelectElement) {
    const count = key + "_count";
    if (el.value !== "YES" && form[count]) {
      if (!confirm("入力済みの台数・人数を消去しますか？")) {
        el.value = form[key];
        return;
      }
      set(count, "");
    }
    set(key, el.value);
  }
  const roomLabel = (i: number) => {
    const num = rooms[i]?.number;
    return rooms.length > 1 ? `部屋${i + 1}${num ? `（${num}）` : ""} 希望部屋タイプ` : `希望部屋タイプ${num ? `（${num}）` : ""}`;
  };
  const guestSource = () => p.latest ?? p.initial;
  const roomHasGuests = (i: number) => {
    const id = rooms[i]?.id;
    return id != null && (guestSource()?.guests ?? []).some(g => g.reservation_room_id === id);
  };
  const addRoom = () => setRooms(rooms.length, { room_id: null, number: null, room_type: "" });
  const removeRoom = (i: number) => setRooms(rooms.filter((_, j) => j !== i));
  const sameRooms = (latest: Draft) =>
    latest.rooms.length === rooms.length &&
    latest.rooms.every((r, i) => r.id === rooms[i].id && r.room_id === rooms[i].room_id && r.room_type === rooms[i].room_type);
  const roomSummary = (list: { room_type: string; number: string | null }[]) =>
    `${list.map(r => `${r.room_type || "未定"}${r.number ? `・${r.number}` : ""}`).join("、")}（${list.length}室）`;
  const useLatestRooms = (list: ReservationRoom[]) =>
    setRooms(list.map(r => ({ id: r.id, room_id: r.room_id, number: r.number, room_type: r.room_type })));
  return <form method="post" autocomplete="off" onSubmit={e => {
    e.preventDefault();
    if (p.latest && (reviewed() !== p.latest.version || !editable())) return;
    const body = new URLSearchParams(form);
    for (const [key] of fields) if (locked(key)) body.delete(key);
    if (state() !== "staying") body.set("rooms", JSON.stringify(rooms.map(r =>
      r.id == null ? { room_type: r.room_type } : { id: r.id, room_type: r.room_type })));
    if (state() !== "draft") body.set("reason", reason());
    if (p.initial) body.set("version", String(p.latest?.version ?? p.initial.version));
    p.save(body);
  }}>
    <Show when={p.latest} keyed>{latest =>
      <div class="conflict" role="alert">
        <strong>別の担当者が更新しました。まだ保存していません。</strong>
        <Show when={["draft", "confirmed", "staying"].includes(latest.state)} fallback={<p>この予約は編集できない状態になりました</p>}>
          <p>差がある項目を確認してください。保存すると下のフォームの値が採用されます。</p>
          <For each={fields}>{([key,label]) => {
            const v = String(latest[key] ?? "");
            return <Show when={v !== form[key]}>
              <p>{label}：最新「{display(key,v)}」／入力中「{display(key,form[key])}」{locked(key) ? "（宿泊中のため、この入力は保存されません）" : ""}
                <button type="button" onClick={() => set(key, v)}>最新値を使う</button></p>
            </Show>;
          }}</For>
          <Show when={!sameRooms(latest)}>
            <p>部屋：最新「{roomSummary(latest.rooms)}」／入力中「{roomSummary(rooms)}」{state() === "staying" ? "（宿泊中のため、この入力は保存されません）" : ""}
              <button type="button" onClick={() => useLatestRooms(latest.rooms)}>最新値を使う</button></p>
          </Show>
        </Show>
        <button type="button" onClick={() => p.reopen(latest)}>入力を破棄して最新版を開く</button>
        <Show when={["draft", "confirmed", "staying"].includes(latest.state)}>
          <label><input type="checkbox" checked={reviewed() === latest.version}
            onChange={e => setReviewed(e.currentTarget.checked ? latest.version : 0)} />差分を確認しました</label>
        </Show>
      </div>}
    </Show>
    <div class="panels">
    <For each={groups}>{group => <article>
      <h3>{group.title}</h3>
      <div class="grid">
      <For each={group.items}>{([key,label,type]) =>
        <label classList={{ wide: key === "notes" }}>{label}
          {type === "choice" ? <select aria-label={label} value={form[key]} disabled={locked(key)} onChange={e => change(key,e.currentTarget)}>
            <For each={Object.entries(choices)}>{([v,l]) => <option value={v}>{l}</option>}</For>
          </select> : type === "textarea" ? <textarea rows={6} maxlength={2000} value={form[key]} disabled={locked(key)} onInput={e => set(key,e.currentTarget.value)} />
          : <input type={type} value={form[key]} min={type === "number" ? (key.endsWith("_count") ? 1 : 0) : undefined}
              disabled={locked(key) || (key.endsWith("_count") && form[key.split("_")[0]] !== "YES" && !form[key])}
              onInput={e => set(key,e.currentTarget.value)} />}
          <Show when={p.issues[key]}><span role="alert">{p.issues[key]}</span></Show>
          <Show when={key === "charge_override" && overrideNotice()}>
            <span class="block text-xs text-amber-700" role="status">手入力の料金は自動では変わりません。必要なら直してください。</span>
          </Show>
        </label>}
      </For>
      <Show when={group.title === "日程・人数"}>
        <For each={rooms}>{(room, i) =>
          <div classList={{ wide: rooms.length > 1, "flex items-end gap-2": rooms.length > 1 }}>
            <label classList={{ "flex-1": rooms.length > 1 }}>{roomLabel(i())}
              <input type="text" maxlength={100} value={room.room_type} disabled={state() === "staying"} onInput={e => setRooms(i(), "room_type", e.currentTarget.value)} />
            </label>
            <Show when={state() !== "staying" && rooms.length > 1}>
              <button class="shrink-0" type="button" aria-label={`部屋${i() + 1}${rooms[i()]?.number ? `（${rooms[i()].number}）` : ""} この部屋を削除`} disabled={roomHasGuests(i())} title={roomHasGuests(i()) ? "宿泊者名を消してから削除できます" : ""} onClick={() => removeRoom(i())}>この部屋を削除</button>
            </Show>
          </div>
        }</For>
        <Show when={state() !== "staying"}>
          <button type="button" disabled={rooms.length >= 30} onClick={addRoom}>＋ 部屋を追加</button>
        </Show>
        <Show when={state() === "confirmed"}>
          <p class="text-xs text-stone-500">追加した部屋には、希望タイプの空室を自動で割り当てます（あとで移動できます）</p>
        </Show>
        <Show when={p.issues.rooms}><span role="alert">{p.issues.rooms}</span></Show>
      </Show>
      </div>
    </article>}</For>
    </div>
    <Show when={state() !== "draft"}>
      <label>変更理由（任意・履歴に残ります）
        <input type="text" maxlength={200} value={reason()} onInput={e => setReason(e.currentTarget.value)} />
        <Show when={p.issues.reason}><span role="alert">{p.issues.reason}</span></Show>
      </label>
    </Show>
    <footer>
      <Show when={state() === "draft"} fallback={
        <>変更は保存時に確定します。部屋が空いていない日程には変更できません。
          <Show when={state() === "staying"}>出発日・食事・駐車場・備考・宿泊料金だけ変更できます。</Show>
        </>
      }>下書きでは客室を確保しません。離席前に保存してください（15分で自動ログアウト）。</Show>
      <button class="btn-primary" disabled={!!p.latest && (reviewed() !== p.latest.version || !editable())}>{p.initial ? "変更を保存" : "下書き保存"}</button>
    </footer>
  </form>;
}
