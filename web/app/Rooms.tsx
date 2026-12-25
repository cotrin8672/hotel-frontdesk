import { createMemo, createSignal, For, onMount, Show } from "solid-js";

type Room = {
  id: number; number: string; floor: string; room_type: string; capacity: number;
  area: number | null; beds: string; equipment: string; available_from: string | null; available_until: string | null;
  needs_cleaning: boolean;
};
type Block = { block_id: number | null; kind?: "block" | "stay"; starts_on: string; ends_on: string; reason: string; booker_name?: string | null; reservation_no?: string | null; reservation_state?: string | null; past?: boolean; guests?: string };
type Row = Room & Block;
const today = () => new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tokyo" }).format(new Date());
const label = new Intl.DateTimeFormat("ja-JP", { month: "numeric", day: "numeric", weekday: "short", timeZone: "UTC" });
function add(day: string, days: number) {
  const date = new Date(day);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

export default function Rooms(p: { login: string; admin: boolean; expired(): void }) {
  const [start, setStart] = createSignal(today());
  const [rows, setRows] = createSignal<Row[]>([]);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const [cell, setCell] = createSignal<{room: Room; day: string; block?: Block}>();
  const days = createMemo(() => Array.from({length: 7}, (_, i) => add(start(), i)));
  const rooms = createMemo(() => [...new Map(rows().map(r => [r.id, r])).values()]);
  const types = createMemo(() => [...new Set(rooms().map(r => r.room_type))]);
  let dialog!: HTMLDialogElement;
  const headers = () => ({ "X-Staff-ID": p.login });
  async function load(day: string) {
    if (!day || day < "0001-01-01" || day > "9999-12-25") return;
    setBusy(true);
    setError("");
    try {
      const res = await fetch(`/api/rooms?from=${day}`, {headers: headers(), signal: AbortSignal.timeout(8000)});
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      setRows(await res.json());
      setStart(day);
    } catch {
      setRows([]);
      setError("客室表を読み込めません。再読み込みしてください。");
    } finally {
      setBusy(false);
    }
  }
  onMount(() => void load(start()));
  async function submit(e: SubmitEvent & {currentTarget: HTMLFormElement}) {
    e.preventDefault();
    if (busy()) return;
    const target = cell();
    const body = new URLSearchParams();
    new FormData(e.currentTarget).forEach((v, k) => body.set(k, String(v)));
    if (target) body.set("room_id", String(target.room.id));
    if (target?.block) body.set("block_id", String(target.block.block_id));
    const action = !target ? "" : target.block ? "/release" : "/block";
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/rooms"+action, {method: "POST", headers: headers(), body, signal: AbortSignal.timeout(8000)});
      if (res.status === 401) return p.expired();
      if (res.status === 409) return setError(!target ? "その部屋番号は登録済みです。" :
        "既存の休止と重なるか、別の担当者が変更しました。客室表を再読み込みしてください。");
      if (res.status === 422) return setError("入力内容を確認してください。休止は客室の利用期間内で、再開日を開始日より後にします。");
      if (!res.ok) throw new Error();
      dialog.close();
      await load(start());
    } catch {
      setError("保存結果が不明です。再送する前に客室表を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  async function markCleaned(room: Room) {
    if (busy()) return;
    setBusy(true);
    setError("");
    try {
      const res = await fetch(`/api/rooms/${room.id}/cleaned`, {method: "POST", headers: headers(), signal: AbortSignal.timeout(8000)});
      if (res.status === 401) return p.expired();
      if (res.status !== 204 && res.status !== 409) throw new Error();
      await load(start());
      if (res.status === 409 && !error()) setError(`${room.number}は別の担当者が清掃完了を記録済みです。`);
    } catch {
      setError("保存結果が不明です。客室表を再読み込みして清掃状態を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  function show(value?: ReturnType<typeof cell>) {
    setError("");
    setCell(value);
    if (!value) dialog.querySelector("form")!.reset();
    dialog.showModal();
  }
  return <>
    <fieldset disabled={busy()}>
      <header><h2>客室表 <small>{rooms().length}室</small></h2>
        <Show when={p.admin}><button onClick={() => show()}>＋ 客室登録</button></Show>
      </header>
      <p>確定・宿泊中の客室割当と休止を表示しています。「休止なし」は販売可能な空室を意味しません。清掃待ちの部屋は清掃完了を記録するまでチェックインできません。退室済みの宿泊は「宿泊済」と表示します。</p>
      <nav aria-label="表示期間">
        <button onClick={() => void load(add(start(), -7))}>前の7日</button>
        <input aria-label="表示開始日" type="date" min="0001-01-01" max="9999-12-25" value={start()}
          onChange={e => { if (e.currentTarget.validity.valid && e.currentTarget.value) void load(e.currentTarget.value); else e.currentTarget.value = start(); }} />
        <button onClick={() => void load(add(start(), 7))}>次の7日</button>
        <button onClick={() => void load(today())}>今日</button>
        <button onClick={() => void load(start())}>再読み込み</button>
      </nav>
      <Show when={error() && !dialog.open}><p role="alert">{error()}</p></Show>
      <Show when={!rooms().length && !busy() && !error()}><p>まだ客室が登録されていません。</p></Show>
      <div class="room-scroll">
        <table class="rooms">
          <thead><tr><th scope="col">部屋・定員</th>
            <For each={days()}>{day => <th scope="col">{label.format(new Date(day))}</th>}</For>
          </tr></thead>
          <tbody><For each={rooms()}>{room => {
            const periods = rows().filter(r => r.id === room.id && r.block_id);
            return <tr><th scope="row"><strong>{room.number}</strong> {room.floor}
              <small>{room.room_type} · {room.capacity}名</small>
              <For each={periods.filter(b => !b.past && b.reservation_state === "staying" && b.ends_on <= today())}>{b =>
                <span class="mt-1 block text-xs text-rose-700">{b.ends_on < today() ? "出発日超過" : "本日出発"}・未チェックアウト {b.reservation_no}</span>}
              </For>
              <Show when={room.needs_cleaning}>
                <span class="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-amber-800"><span class="h-2 w-2 shrink-0 rounded-full bg-amber-500" />清掃待ち
                  <button class="ml-auto" aria-label={`${room.number} 清掃完了を記録`} onClick={() => void markCleaned(room)}>清掃完了</button></span>
              </Show></th>
              <For each={days()}>{day => {
                const overlaps = (b: Block) => b.starts_on <= day && day < b.ends_on;
                const period = periods.find(b => !b.past && overlaps(b)) ?? periods.find(b => b.past && overlaps(b));
                const past = !!period?.past;
                const stay = period?.kind === "stay";
                const text = past ? "宿泊済" : stay ? (period!.reservation_state === "staying" ? "宿泊中" : "到着予定") : period ? "休止" : null;
                const outside = (room.available_from && day < room.available_from) || (room.available_until && day >= room.available_until);
                return <td><button classList={{blocked: !past && period?.kind === "block", occupied: !past && stay, "text-stone-500": past}}
                  aria-label={`${room.number} ${day} ${text ?? (outside ? "利用期間外" : "休止なし")}`}
                  onClick={() => show({room, day, block: period && !past ? period : undefined})}>{text ?? (outside ? "期間外" : "休止なし")}
                  <Show when={period}><small>{stay ? `${period!.booker_name ?? ""}${period!.reservation_no ?? ""}` : period!.reason}</small></Show>
                </button></td>;
              }}</For>
            </tr>;
          }}</For></tbody>
        </table>
      </div>
    </fieldset>
    <dialog ref={dialog} aria-labelledby="room-heading" onCancel={e => { if (busy()) e.preventDefault(); }}
      onClose={() => { setCell(undefined); setError(""); }}>
      <form method="post" onSubmit={submit}>
        <fieldset disabled={busy()}>
          <header><h2 id="room-heading">{cell() ? `${cell()!.room.number} · ${cell()!.day}` : "客室登録"}</h2>
            <button type="button" onClick={() => dialog.close()}>閉じる</button></header>
          <Show when={cell()} keyed fallback={
            <div class="grid">
              <label>部屋番号<input name="number" required maxlength={32} /></label>
              <label>階<input name="floor" maxlength={16} /></label>
              <label>部屋タイプ<input name="room_type" list="types" required maxlength={64} /></label>
              <datalist id="types"><For each={types()}>{t => <option value={t} />}</For></datalist>
              <label>定員<input name="capacity" type="number" required min="1" /></label>
              <label>面積（㎡）<input name="area" type="number" min="0.01" step="0.01" /></label>
              <label>ベッド構成<input name="beds" maxlength={120} /></label>
              <label>利用開始日<input name="available_from" type="date" /></label>
              <label>利用終了日（当日を含まない）<input name="available_until" type="date" /></label>
              <label class="wide">設備<input name="equipment" maxlength={500} /></label>
              <button class="btn-primary">登録する</button>
            </div>
          }>{({room,day,block}) => <>
            <p>{room.room_type} · 定員{room.capacity}名 {room.area ? `· ${room.area}㎡` : ""}</p>
            <p>{room.beds} {room.equipment}</p>
            <p>利用開始：{room.available_from ?? "制限なし"} ／ 終了（当日を除く）：{room.available_until ?? "制限なし"}</p>
            <For each={rows().filter(r => r.id === room.id && r.block_id && r.kind === "stay" && r.starts_on <= day && day < r.ends_on)}>{b =>
              <p class="stay-info">{b.reservation_no} · {b.booker_name}様<br />
                {b.starts_on} 〜 {b.ends_on}（{b.past ? "宿泊済" : b.reservation_state === "staying" ? "宿泊中" : "到着予定"}）<Show when={b.guests}><br />宿泊者：{b.guests}</Show></p>
            }</For>
            <Show when={block}>{b => <Show when={b().kind === "block"}>
              <p class="conflict">{b().starts_on} から休止 ／ {b().ends_on} 再開<br />{b().reason}</p>
              <Show when={p.admin}><button>この休止を全期間解除</button></Show>
            </Show>}</Show>
            <Show when={!block}>
              <Show when={p.admin && (!room.available_from || day >= room.available_from) && (!room.available_until || day < room.available_until)}>
                <div class="grid">
                  <label>休止開始日<input type="date" name="starts_on" value={day} required /></label>
                  <label>再開日（休止に含まない）<input type="date" name="ends_on" value={add(day,1)} required /></label>
                  <label class="wide">休止理由<input name="reason" maxlength={200} required /></label>
                  <button>期間を指定して休止</button>
                </div>
              </Show>
            </Show>
          </>}</Show>
          <Show when={error()}><p role="alert">{error()}</p></Show>
        </fieldset>
      </form>
    </dialog>
  </>;
}
