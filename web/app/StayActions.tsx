import { createSignal, For, Show } from "solid-js";
import type { Draft, ReservationRoom } from "./DraftForm";

type Room = { id: number; number: string; room_type: string; capacity: number };
type Mode = "confirm" | "move" | "cancel";
type Slot = { key: number; room: ReservationRoom | null; label: string; type: string; party: number; rooms: Room[] };
const stateLabel: Record<string, string> = {
  draft: "下書き", confirmed: "確定", staying: "宿泊中", completed: "宿泊完了", cancelled: "取消",
};
export { stateLabel };
const today = () => new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tokyo" }).format(new Date());
const groupKey = (type: string, party: number) => `${type}\u0000${party}`;

export default function StayActions(p: { draft: Draft; login: string; updated: (d: Draft) => void; expired: () => void }) {
  const [mode, setMode] = createSignal<Mode>();
  const [moveRoomId, setMoveRoomId] = createSignal<number | null>(null);
  const [slots, setSlots] = createSignal<Slot[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [loaded, setLoaded] = createSignal(false);
  const [picked, setPicked] = createSignal<Record<number, string>>({});
  const [reason, setReason] = createSignal("");
  const [message, setMessage] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  let dialog!: HTMLDialogElement;
  let seq = 0;
  const d = () => p.draft;
  const rooms = () => d().rooms ?? [];
  const assigned = () => rooms().filter(r => r.stay_id !== null && r.number);
  const isMulti = () => rooms().length > 1;
  const party = () => Number(d().adults ?? 0) + Number(d().children ?? 0);
  const roomGuests = (id: number) => (d().guests ?? []).filter(g => g.reservation_room_id === id).length;
  const guestsReady = () => (d().guests ?? []).length > 0 && (rooms().length === 0 || rooms().every(r => roomGuests(r.id) > 0));
  const headers = () => ({ "X-Staff-ID": p.login });
  const moveTarget = () => rooms().find(r => r.id === moveRoomId());
  const pickedRoom = (slot: Slot) => slot.rooms.find(r => String(r.id) === picked()[slot.key]);
  const allPicked = () => slots().length > 0 && slots().every(s => !!pickedRoom(s));
  const capacitySum = () => slots().reduce((sum, s) => sum + (pickedRoom(s)?.capacity ?? 0), 0);
  const duplicated = () => {
    const values = slots().map(s => picked()[s.key]).filter(v => !!v);
    return new Set(values).size !== values.length;
  };
  const confirmReady = () => allPicked() && !duplicated() && capacitySum() >= party();
  const canSubmit = () => mode() === "cancel" ? !!reason().trim() : mode() === "confirm" ? confirmReady() : allPicked();
  const dialogTypes = () => {
    const list = mode() === "move"
      ? [moveTarget()?.assigned_type ?? moveTarget()?.room_type]
      : rooms().map(r => r.room_type);
    return [...new Set(list.filter((t): t is string => !!t))].join("・");
  };
  const dialogParty = () => mode() === "move" ? (slots()[0]?.party ?? party()) : party();

  async function load(target: Mode, token: number) {
    if (target !== "confirm" && target !== "move") return;
    const list = rooms();
    let next: Slot[];
    if (target === "confirm") {
      next = list.map((r, i) => {
        const type = String(r.room_type);
        return {
          key: r.id, room: r,
          label: list.length === 1 ? "割り当てる部屋" : `部屋${i + 1}（${type}）`,
          type, party: list.length === 1 ? Math.max(party(), roomGuests(r.id)) : Math.max(1, roomGuests(r.id)), rooms: [],
        };
      });
    } else {
      const t = list.find(r => r.id === moveRoomId());
      if (!t) return;
      const otherCap = assigned().filter(r => r.id !== t.id).reduce((sum, r) => sum + Number(r.capacity ?? 0), 0);
      next = [{
        key: t.id, room: t, label: "割り当てる部屋", type: "",
        party: Math.max(1, roomGuests(t.id), party() - otherCap), rooms: [],
      }];
    }
    setSlots(next);
    setPicked({});
    setLoaded(false);
    setLoading(true);
    const from = target === "move" && d().state === "staying" ? today() : String(d().check_in);
    const to = String(d().check_out);
    const groups = new Map<string, { type: string; party: number }>();
    for (const s of next) {
      const k = groupKey(s.type, s.party);
      if (!groups.has(k)) groups.set(k, { type: s.type, party: s.party });
    }
    const assignedIds = new Set(assigned().map(r => r.room_id));
    const found = new Map<string, Room[]>();
    let expired = false;
    try {
      await Promise.all([...groups.entries()].map(async ([k, g]) => {
        const params = new URLSearchParams({ type: g.type, party: String(g.party), from, to });
        const res = await fetch(`/api/rooms/available?${params}`, { headers: headers(), signal: AbortSignal.timeout(8000) });
        if (res.status === 401) { expired = true; return; }
        if (!res.ok) throw new Error();
        const all: Room[] = await res.json();
        found.set(k, target === "move" ? all.filter(r => !assignedIds.has(r.id)) : all);
      }));
      if (token !== seq) return;
      if (expired) return p.expired();
      const withRooms = next.map(s => ({ ...s, rooms: found.get(groupKey(s.type, s.party)) ?? [] }));
      const used = new Set<number>();
      const picks: Record<number, string> = {};
      for (const s of [...withRooms].sort((a, b) => a.rooms.length - b.rooms.length)) {
        const choice = s.rooms.find(r => !used.has(r.id));
        if (choice) used.add(choice.id);
        picks[s.key] = choice ? String(choice.id) : "";
      }
      setSlots(withRooms);
      setPicked(picks);
      setLoaded(true);
    } catch {
      if (token === seq) setMessage("空室を確認できません。再読み込みしてください。");
    } finally {
      if (token === seq) setLoading(false);
    }
  }
  function show(target: Mode, roomId?: number) {
    const token = ++seq;
    setMessage("");
    setReason("");
    setSlots([]);
    setPicked({});
    setLoaded(false);
    setLoading(false);
    setMoveRoomId(roomId ?? null);
    setMode(target);
    dialog.showModal();
    void load(target, token);
  }
  async function act() {
    const target = mode();
    if (!target || busy()) return;
    let path: string;
    const body = new URLSearchParams({ version: String(d().version) });
    if (target === "confirm") {
      if (!allPicked()) return setMessage("割り当てる部屋を選んでください");
      if (duplicated()) return setMessage("同じ部屋を重ねて選べません");
      if (!confirmReady()) return setMessage("選んだ部屋の定員合計が人数に足りません");
      path = "confirm";
      for (const s of slots()) body.append("room_id", picked()[s.key]);
    } else if (target === "move") {
      const rid = moveRoomId();
      const id = rid != null ? picked()[rid] : "";
      if (rid == null || !id) return setMessage("新しい部屋を選んでください");
      path = "move";
      body.set("reservation_room_id", String(rid));
      body.set("room_id", id);
    } else {
      if (!reason().trim()) return setMessage("取消理由を入力してください");
      path = "cancel";
      body.set("reason", reason());
    }
    setBusy(true);
    setMessage("");
    try {
      const res = await fetch(`/api/reservations/${d().id}/${path}`, { method: "POST", headers: headers(), body, signal: AbortSignal.timeout(10000) });
      if (res.status === 401) return p.expired();
      if (res.status === 409) {
        p.updated(await res.json());
        dialog.close();
        setMessage("別の変更または空室の競合がありました。最新の内容を確認してください。");
        return;
      }
      if (res.status === 422) return setMessage(target === "confirm" ? "必須項目、定員合計、部屋ごとの定員、部屋タイプを確認してください"
        : target === "move" ? "移動できません。定員・利用期間と、宿泊中の移動では移動先の清掃完了・前のお客様のチェックアウト、出発日前であることを確認してください" : "入力内容を確認してください");
      if (!res.ok) throw new Error();
      p.updated(await res.json());
      dialog.close();
    } catch {
      setMessage("処理結果が不明です。再読み込みして状態を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  const yen = (n: number) => `${n.toLocaleString("ja-JP")}円`;
  const checkout = () => {
    const b = d().balance;
    if (b != null && b > 0 && !confirm(`未収が ${yen(b)} あります。このままチェックアウトしますか？`)) return;
    void direct("checkout");
  };
  async function direct(action: "checkin" | "checkout") {
    if (busy()) return;
    setBusy(true);
    setMessage("");
    try {
      const res = await fetch(`/api/reservations/${d().id}/${action}`, {
        method: "POST", headers: headers(), body: new URLSearchParams({ version: String(d().version) }), signal: AbortSignal.timeout(8000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 409) { p.updated(await res.json()); return setMessage("状態が変わりました。最新の内容を確認してください。"); }
      if (res.status === 422) return setMessage(action === "checkin"
        ? "チェックインできません。到着日・出発日、すべての部屋の宿泊者名、清掃完了と前のお客様のチェックアウトを客室表で確認してください。"
        : "チェックアウトできません。再読み込みして状態を確認してください。");
      if (!res.ok) throw new Error();
      p.updated(await res.json());
    } catch {
      setMessage("処理結果が不明です。再読み込みして状態を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  return <>
    <Show when={d().state === "draft" || d().state === "confirmed"}>
      <nav aria-label="予約の操作">
        <Show when={d().state === "draft"}>
          <button class="btn-primary" disabled={d().missing.length > 0} title={d().missing.length ? "不足項目を入力してから確定します" : ""} onClick={() => show("confirm")}>予約を確定</button>
        </Show>
        <Show when={d().state === "confirmed"}>
          <button class="btn-primary" disabled={today() < String(d().check_in) || today() >= String(d().check_out) || !guestsReady()} title={today() < String(d().check_in) ? "到着日以降にチェックインできます" : today() >= String(d().check_out) ? "出発日を過ぎています。編集で日程を変更してください" : !guestsReady() ? (isMulti() ? "すべての部屋に宿泊者名を登録してからチェックインします" : "宿泊者名を登録してからチェックインします") : ""} onClick={() => void direct("checkin")}>チェックイン</button>
        </Show>
        <Show when={assigned().length > 0}>
          <For each={assigned()}>{r =>
            <button onClick={() => show("move", r.id)}>{assigned().length === 1 ? "部屋移動" : `${r.number}を移動`}</button>
          }</For>
        </Show>
        <button onClick={() => show("cancel")}>予約を取消</button>
      </nav>
    </Show>
    <For each={assigned()}>{r =>
      <p class="stay-info">割当客室：<strong>{r.number}</strong>（{r.assigned_type}）{r.starts_on} 〜 {r.ends_on}</p>
    }</For>
    <Show when={d().state === "staying"}>
      <nav><button class="btn-primary" onClick={checkout}>チェックアウト</button>
        <For each={assigned()}>{r =>
          <button disabled={today() >= String(d().check_out)} title={today() >= String(d().check_out) ? "出発日以降は移動できません。延泊する場合は編集で出発日を変更してください" : ""}
            onClick={() => show("move", r.id)}>{assigned().length === 1 ? "部屋移動" : `${r.number}を移動`}</button>
        }</For></nav>
    </Show>
    <Show when={message()}><p role="alert">{message()}</p></Show>
    <dialog ref={dialog} aria-label="予約の操作" onCancel={e => { if (busy()) e.preventDefault(); }} onClose={() => { seq++; }}>
      <fieldset disabled={busy()}>
        <header>
          <h2>{mode() === "confirm" ? "予約を確定・部屋割当"
            : mode() === "move" ? (moveTarget() ? `部屋移動（${moveTarget()?.number ?? ""}）` : "部屋移動")
            : "予約を取消"}</h2>
          <button type="button" onClick={() => dialog.close()}>閉じる</button>
        </header>
        <Show when={mode() !== "cancel"} fallback={
          <>
            <p>取消すると客室の割当も解除されます。理由は履歴に残ります。</p>
            <label>取消理由<input value={reason()} maxlength={200} required onInput={e => setReason(e.currentTarget.value)} /></label>
          </>
        }>
          <Show when={mode() === "move" && d().state === "staying"}>
            <p>チェックアウト予定日まで、今日から新しい部屋へ移動します。</p>
          </Show>
          <Show when={loading()}><p role="status">空室を確認しています…</p></Show>
          <p>{dialogTypes()}・{mode() === "move" && isMulti() ? `定員${dialogParty()}名以上` : `${dialogParty()}名`}・{String(d().check_in)} 〜 {String(d().check_out)}</p>
          <For each={slots()}>{slot =>
            <Show when={slot.rooms.length} fallback={<Show when={loaded()}><p>{slots().length > 1 ? `${slot.label}：` : ""}割り当てできる空室がありません。休止や利用期間も確認してください。</p></Show>}>
              <label>{slot.label}
                <select value={picked()[slot.key] ?? ""} onChange={e => {
                  const value = e.currentTarget.value;
                  setPicked(prev => ({ ...prev, [slot.key]: value }));
                }}>
                  <Show when={!pickedRoom(slot)}>
                    <option value="">選択してください</option>
                  </Show>
                  <For each={slot.rooms}>{room =>
                    <option value={room.id}>{room.number}（{room.room_type}・定員{room.capacity}名）</option>}
                  </For>
                </select>
              </label>
            </Show>
          }</For>
          <Show when={mode() === "confirm" && loaded() && !loading() && slots().some(s => s.rooms.length > 0 && !pickedRoom(s))}>
            <p role="alert">割り当てる部屋を選んでください。空室が部屋数に足りない場合は確定できません</p>
          </Show>
          <Show when={mode() === "confirm" && duplicated()}>
            <p role="alert">同じ部屋を重ねて選べません</p>
          </Show>
          <Show when={mode() === "confirm" && allPicked() && !duplicated() && capacitySum() < party()}>
            <p role="alert">選んだ部屋の定員合計が人数に足りません</p>
          </Show>
        </Show>
        <Show when={message()}><p role="alert">{message()}</p></Show>
        <footer>
          <button type="button" class="btn-primary" onClick={() => void act()} disabled={!canSubmit()}>
            {mode() === "confirm" ? "確定して部屋を割り当てる" : mode() === "move" ? "移動する" : "取消する"}
          </button>
        </footer>
      </fieldset>
    </dialog>
  </>;
}
