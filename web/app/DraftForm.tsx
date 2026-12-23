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
export type Draft = { id: string; reservation_no: string; version: number; state: string; missing: string[]; rooms: ReservationRoom[]; guests: { id: number; name: string; kana: string; reservation_room_id: number }[] } & Record<Key, string | number | null>;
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
      <div classList={{ wide: key === "notes" }}><dt>{label}</dt><dd>{display(key, String(p.draft[key] ?? ""))}</dd></div>}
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
  const [form, set] = createStore<Record<string,string>>(Object.fromEntries(fields.map(([k,,t]) =>
    [k, String(p.initial?.[k] ?? (t === "choice" ? "UNKNOWN" : ""))])));
  const initialRooms = p.initial?.rooms.map(r => ({ id: r.id, room_type: r.room_type }));
  const [rooms, setRooms] = createStore<{ id?: number; room_type: string }[]>(initialRooms?.length ? initialRooms : [{ room_type: "" }]);
  const [reviewed, setReviewed] = createSignal(0);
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
  const roomLabel = (i: number) => rooms.length > 1 ? `部屋${i + 1} 希望部屋タイプ` : "希望部屋タイプ";
  const guestSource = () => p.latest ?? p.initial;
  const roomHasGuests = (i: number) => {
    const id = rooms[i]?.id;
    return id != null && (guestSource()?.guests ?? []).some(g => g.reservation_room_id === id);
  };
  const addRoom = () => setRooms(rooms.length, { room_type: "" });
  const removeRoom = (i: number) => setRooms(rooms.filter((_, j) => j !== i));
  const sameRooms = (latest: Draft) =>
    latest.rooms.length === rooms.length &&
    latest.rooms.every((r, i) => r.id === rooms[i].id && r.room_type === rooms[i].room_type);
  const roomSummary = (list: { room_type: string }[]) =>
    `${list.map(r => r.room_type || "未定").join("、")}（${list.length}室）`;
  const useLatestRooms = (list: ReservationRoom[]) =>
    setRooms(list.map(r => ({ id: r.id, room_type: r.room_type })));
  return <form method="post" autocomplete="off" onSubmit={e => {
    e.preventDefault();
    if (p.latest && reviewed() !== p.latest.version) return;
    const body = new URLSearchParams(form);
    body.set("rooms", JSON.stringify(rooms.map(r =>
      r.id == null ? { room_type: r.room_type } : { id: r.id, room_type: r.room_type })));
    if (p.initial) body.set("version", String(p.latest?.version ?? p.initial.version));
    p.save(body);
  }}>
    <Show when={p.latest} keyed>{latest =>
      <div class="conflict" role="alert">
        <strong>別の担当者が更新しました。まだ保存していません。</strong>
        <p>差がある項目を確認してください。保存すると下のフォームの値が採用されます。</p>
        <For each={fields}>{([key,label]) => {
          const v = String(latest[key] ?? "");
          return <Show when={v !== form[key]}>
            <p>{label}：最新「{display(key,v)}」／入力中「{display(key,form[key])}」
              <button type="button" onClick={() => set(key, v)}>最新値を使う</button></p>
          </Show>;
        }}</For>
        <Show when={!sameRooms(latest)}>
          <p>部屋：最新「{roomSummary(latest.rooms)}」／入力中「{roomSummary(rooms)}」
            <button type="button" onClick={() => useLatestRooms(latest.rooms)}>最新値を使う</button></p>
        </Show>
        <button type="button" onClick={() => p.reopen(latest)}>入力を破棄して最新版を開く</button>
        <label><input type="checkbox" checked={reviewed() === latest.version}
          onChange={e => setReviewed(e.currentTarget.checked ? latest.version : 0)} />差分を確認しました</label>
      </div>}
    </Show>
    <div class="panels">
    <For each={groups}>{group => <article>
      <h3>{group.title}</h3>
      <div class="grid">
      <For each={group.items}>{([key,label,type]) =>
        <label classList={{ wide: key === "notes" }}>{label}
          {type === "choice" ? <select aria-label={label} value={form[key]} onChange={e => change(key,e.currentTarget)}>
            <For each={Object.entries(choices)}>{([v,l]) => <option value={v}>{l}</option>}</For>
          </select> : type === "textarea" ? <textarea rows={6} maxlength={2000} value={form[key]} onInput={e => set(key,e.currentTarget.value)} />
          : <input type={type} value={form[key]} min={type === "number" ? (key.endsWith("_count") ? 1 : 0) : undefined}
              disabled={key.endsWith("_count") && form[key.split("_")[0]] !== "YES" && !form[key]}
              onInput={e => set(key,e.currentTarget.value)} />}
          <Show when={p.issues[key]}><span role="alert">{p.issues[key]}</span></Show>
        </label>}
      </For>
      <Show when={group.title === "日程・人数"}>
        <For each={rooms}>{(room, i) =>
          <div classList={{ wide: rooms.length > 1, "flex items-end gap-2": rooms.length > 1 }}>
            <label classList={{ "flex-1": rooms.length > 1 }}>{roomLabel(i())}
              <input type="text" maxlength={100} value={room.room_type} onInput={e => setRooms(i(), "room_type", e.currentTarget.value)} />
            </label>
            <Show when={rooms.length > 1}>
              <button class="shrink-0" type="button" aria-label={`部屋${i() + 1} この部屋を削除`} disabled={roomHasGuests(i())} title={roomHasGuests(i()) ? "宿泊者名を消してから削除できます" : ""} onClick={() => removeRoom(i())}>この部屋を削除</button>
            </Show>
          </div>
        }</For>
        <button type="button" disabled={rooms.length >= 30} onClick={addRoom}>＋ 部屋を追加</button>
        <Show when={p.issues.rooms}><span role="alert">{p.issues.rooms}</span></Show>
      </Show>
      </div>
    </article>}</For>
    </div>
    <footer>下書きでは客室を確保しません。離席前に保存してください（15分で自動ログアウト）。
      <button class="btn-primary" disabled={!!p.latest && reviewed() !== p.latest.version}>{p.initial ? "変更を保存" : "下書き保存"}</button>
    </footer>
  </form>;
}
