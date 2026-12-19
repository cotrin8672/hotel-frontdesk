import { createSignal, For, Show } from "solid-js";
import type { Draft } from "./DraftForm";

type Room = { id: number; number: string; room_type: string; capacity: number };
type Mode = "confirm" | "move" | "cancel";
const stateLabel: Record<string, string> = {
  draft: "下書き", confirmed: "確定", staying: "宿泊中", completed: "宿泊完了", cancelled: "取消",
};
export { stateLabel };
const today = () => new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tokyo" }).format(new Date());

export default function StayActions(p: { draft: Draft; login: string; updated: (d: Draft) => void; expired: () => void }) {
  const [mode, setMode] = createSignal<Mode>();
  const [rooms, setRooms] = createSignal<Room[]>([]);
  const [roomId, setRoomId] = createSignal("");
  const [reason, setReason] = createSignal("");
  const [message, setMessage] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  let dialog!: HTMLDialogElement;
  const d = () => p.draft;
  const party = () => Number(d().adults ?? 0) + Number(d().children ?? 0);
  const headers = () => ({ "X-Staff-ID": p.login });

  async function available(target: Mode) {
    if (target !== "confirm" && target !== "move") return;
    const from = target === "move" && d().state === "staying" ? today() : String(d().check_in);
    const to = String(d().check_out);
    const params = new URLSearchParams({
      type: target === "confirm" ? String(d().room_type) : "", party: String(party()), from, to,
    });
    setRooms([]);
    try {
      const res = await fetch(`/api/rooms/available?${params}`, { headers: headers(), signal: AbortSignal.timeout(8000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      const list: Room[] = (await res.json()).filter((r: Room) => r.id !== d().stay?.room_id);
      setRooms(list);
      setRoomId(String(list[0]?.id ?? ""));
    } catch {
      setMessage("空室を確認できません。再読み込みしてください。");
    }
  }
  function show(target: Mode) {
    setMessage("");
    setReason("");
    setRoomId("");
    setRooms([]);
    setMode(target);
    dialog.showModal();
    void available(target);
  }
  async function act() {
    const target = mode();
    if (!target || busy()) return;
    let path: string;
    const body = new URLSearchParams({ version: String(d().version) });
    if (target === "confirm") {
      if (!roomId()) return setMessage("割り当てる部屋を選んでください");
      path = "confirm";
      body.set("room_id", roomId());
    } else if (target === "move") {
      if (!roomId()) return setMessage("新しい部屋を選んでください");
      path = "move";
      body.set("room_id", roomId());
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
      if (res.status === 422) return setMessage(target === "confirm" ? "必須項目、定員、日付、部屋タイプを確認してください"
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
        ? "チェックインできません。到着日・出発日、宿泊者名の登録、客室の清掃完了と前のお客様のチェックアウトを客室表で確認してください。"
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
          <button class="btn-primary" disabled={today() < String(d().check_in) || today() >= String(d().check_out) || !(d().guests ?? []).length} title={today() < String(d().check_in) ? "到着日以降にチェックインできます" : today() >= String(d().check_out) ? "出発日を過ぎています。取消して作り直してください" : !(d().guests ?? []).length ? "宿泊者名を登録してからチェックインします" : ""} onClick={() => void direct("checkin")}>チェックイン</button>
        </Show>
        <Show when={d().stay}>
          <button onClick={() => show("move")}>部屋移動</button>
        </Show>
        <button onClick={() => show("cancel")}>予約を取消</button>
      </nav>
    </Show>
    <Show when={d().stay}>
      {stay => <p class="stay-info">割当客室：<strong>{stay().number}</strong>（{stay().room_type}）{stay().starts_on} 〜 {stay().ends_on}</p>}
    </Show>
    <Show when={d().state === "staying"}>
      <nav><button class="btn-primary" onClick={() => void direct("checkout")}>チェックアウト</button>
        <Show when={d().stay}><button disabled={today() >= String(d().check_out)} title={today() >= String(d().check_out) ? "出発日以降は移動できません" : ""}
          onClick={() => show("move")}>部屋移動</button></Show></nav>
    </Show>
    <Show when={message()}><p role="alert">{message()}</p></Show>
    <dialog ref={dialog} aria-label="予約の操作" onCancel={e => { if (busy()) e.preventDefault(); }}>
      <fieldset disabled={busy()}>
        <header>
          <h2>{mode() === "confirm" ? "予約を確定・部屋割当" : mode() === "move" ? "部屋移動" : "予約を取消"}</h2>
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
          <p>{String(d().room_type)}・{party()}名・{String(d().check_in)} 〜 {String(d().check_out)}</p>
          <Show when={rooms().length} fallback={<p>割り当てできる空室がありません。休止や利用期間も確認してください。</p>}>
            <label>割り当てる部屋
              <select value={roomId()} onChange={e => setRoomId(e.currentTarget.value)}>
                <For each={rooms()}>{room =>
                  <option value={room.id}>{room.number}（{room.room_type}・定員{room.capacity}名）</option>}
                </For>
              </select>
            </label>
          </Show>
        </Show>
        <Show when={message()}><p role="alert">{message()}</p></Show>
        <footer>
          <button type="button" class="btn-primary" onClick={() => void act()} disabled={(mode() !== "cancel" && !roomId()) || (mode() === "cancel" && !reason().trim())}>
            {mode() === "confirm" ? "確定して部屋を割り当てる" : mode() === "move" ? "移動する" : "取消する"}
          </button>
        </footer>
      </fieldset>
    </dialog>
  </>;
}
