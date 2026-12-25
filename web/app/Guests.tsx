import { createSignal, For, onCleanup, Show } from "solid-js";
import { createStore } from "solid-js/store";
import type { Draft } from "./DraftForm";

type Room = NonNullable<Draft["rooms"]>[number];
type Row = { name: string; kana: string; room: number };

function roomLabel(index: number, room: Room) {
  const parts = [room.room_type, room.number].filter(Boolean);
  return `部屋${index + 1}${parts.length ? `（${parts.join("・")}）` : ""}`;
}

export default function Guests(p: { draft: Draft; login: string; updated: (d: Draft) => void; expired: () => void; onEditing: (editing: boolean) => void }) {
  const [editing, setEditing] = createSignal(false);
  const [rows, setRows] = createStore<Row[]>([]);
  const [editRooms, setEditRooms] = createSignal<Room[]>([]);
  const [message, setMessage] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  // Version seen when editing began; other actions on this screen may refresh p.draft meanwhile.
  const [base, setBase] = createSignal(0);
  const canEdit = () => p.draft.state === "draft" || p.draft.state === "confirmed";
  const multiDisplay = () => (p.draft.rooms ?? []).length > 1;
  onCleanup(() => p.onEditing(false));

  function openEditor() {
    setMessage("");
    setBase(p.draft.version);
    const rooms = p.draft.rooms ?? [];
    setEditRooms([...rooms]);
    const all = p.draft.guests ?? [];
    const initial: Row[] = [];
    for (const r of rooms) {
      const found = all.filter(g => g.reservation_room_id === r.id).map(g => ({ name: g.name, kana: g.kana, room: r.id }));
      if (found.length) initial.push(...found);
      else initial.push({ name: "", kana: "", room: r.id });
    }
    if (!initial.length) initial.push({ name: "", kana: "", room: 0 });
    setRows(initial);
    setEditing(true);
    p.onEditing(true);
  }
  function change(row: Row, key: "name" | "kana", value: string) {
    const i = rows.indexOf(row);
    if (i >= 0) setRows(i, key, value);
  }
  function addRow(roomId: number) {
    setRows(all => [...all, { name: "", kana: "", room: roomId }]);
  }
  function remove(row: Row) {
    const i = rows.indexOf(row);
    if (i >= 0) setRows(all => all.filter((_, j) => j !== i));
  }
  const roomRows = (roomId: number) => rows.filter(r => r.room === roomId);

  function RowFields(props: { row: Row; index: () => number; label: () => string; canDelete: () => boolean }) {
    return (
      <div class="grid mb-2">
        <label>氏名<span class="sr-only">{props.label()}</span>
          <input value={props.row.name} maxlength={100} placeholder={`宿泊者${props.index() + 1} 氏名`} onInput={e => change(props.row, "name", e.currentTarget.value)} /></label>
        <label>フリガナ（任意）<Show when={editRooms().length > 1}><span class="sr-only">{props.label()}</span></Show>
          <input value={props.row.kana} maxlength={100} placeholder="カタカナ" onInput={e => change(props.row, "kana", e.currentTarget.value)} /></label>
        <Show when={props.canDelete()}><button type="button" class="self-end" aria-label={editRooms().length > 1 ? `${props.label()} この行を削除` : "この行を削除"} onClick={() => remove(props.row)}>この行を削除</button></Show>
      </div>
    );
  }

  async function save() {
    if (busy()) return;
    const guests = rows.filter(g => g.name.trim() || g.kana.trim())
      .map(g => ({ name: g.name.trim(), kana: g.kana.trim(), reservation_room_id: g.room }));
    if (guests.some(g => !g.name)) return setMessage("氏名を入力してください（フリガナは任意）");
    setBusy(true);
    setMessage("");
    try {
      const res = await fetch(`/api/reservations/${p.draft.id}/guests`, {
        method: "POST",
        headers: { "X-Staff-ID": p.login },
        body: new URLSearchParams({ version: String(base()), guests: JSON.stringify(guests) }),
        signal: AbortSignal.timeout(8000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 409) {
        p.updated(await res.json());
        setEditing(false);
        p.onEditing(false);
        return setMessage("別の担当者が更新しました。最新の宿泊者名を確認してから、必要なら再度編集してください。");
      }
      if (res.status === 422) return setMessage("保存できません。予約の状態（下書き・確定のみ編集可）と、氏名・フリガナ（各100文字・30名まで）、同じ方を複数の部屋に登録していないか、部屋の定員を確認してください");
      if (!res.ok) throw new Error();
      p.updated(await res.json());
      setEditing(false);
      p.onEditing(false);
    } catch {
      setMessage("保存結果が不明です。再読み込みして宿泊者名を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  return (
    <article class="mt-3">
      <header><h3>宿泊者名（実宿泊者）</h3>
        <Show when={canEdit() && !editing()}><button onClick={openEditor}>{(p.draft.guests ?? []).length ? "編集" : "登録"}</button></Show>
      </header>
      <Show when={!(editing() && canEdit())} fallback={
        <form onSubmit={e => { e.preventDefault(); void save(); }}>
          <fieldset disabled={busy()}>
            <p class="mb-2 text-xs text-stone-500">チェックイン前に、実際に宿泊する方の氏名を登録してください。予約者と異なる場合もここに入力します。</p>
            <Show when={editRooms().length > 1} fallback={
              <For each={rows}>{(row, i) =>
                <RowFields row={row} index={() => i()} label={() => `${i() + 1}名目`} canDelete={() => rows.length > 1} />
              }</For>
            }>
              <For each={editRooms()}>{(room, ri) =>
                <>
                  <h4 class="mt-2 text-sm font-medium">{roomLabel(ri(), room)}</h4>
                  <For each={roomRows(room.id)}>{(row, i) =>
                    <RowFields row={row} index={() => i()} label={() => `${roomLabel(ri(), room)}の${i() + 1}名目`} canDelete={() => roomRows(room.id).length > 1} />
                  }</For>
                  <button type="button" aria-label={`${roomLabel(ri(), room)}の${roomRows(room.id).length + 1}名目 宿泊者を追加`} onClick={() => addRow(room.id)}>＋ 宿泊者を追加</button>
                </>
              }</For>
            </Show>
            <Show when={message()}><p role="alert">{message()}</p></Show>
            <nav>
              <Show when={editRooms().length <= 1}>
                <button type="button" onClick={() => addRow(editRooms()[0]?.id ?? 0)}>＋ 宿泊者を追加</button>
              </Show>
              <button type="button" onClick={() => { setEditing(false); p.onEditing(false); setMessage(""); }}>キャンセル</button>
              <button class="btn-primary">宿泊者名を保存</button>
            </nav>
          </fieldset>
        </form>
      }>
        <Show when={multiDisplay()} fallback={
          <Show when={(p.draft.guests ?? []).length} fallback={<p class="text-sm text-stone-500">まだ登録されていません。チェックイン前に登録が必要です。</p>}>
            <ul class="space-y-1 text-sm">
              <For each={p.draft.guests}>{(g, i) =>
                <li><span class="mr-2 text-xs text-stone-500">{i() + 1}</span><strong>{g.name}</strong>{g.kana && <span class="ml-2 text-xs text-stone-500">{g.kana}</span>}</li>}
              </For>
            </ul>
          </Show>
        }>
          <For each={p.draft.rooms ?? []}>{(room, ri) =>
            <>
              <h4 class="mt-2 text-sm font-medium">{roomLabel(ri(), room)}</h4>
              <Show when={(p.draft.guests ?? []).filter(g => g.reservation_room_id === room.id).length} fallback={<p class="text-sm text-stone-500">まだ登録されていません。チェックイン前に登録が必要です。</p>}>
                <ul class="space-y-1 text-sm">
                  <For each={(p.draft.guests ?? []).filter(g => g.reservation_room_id === room.id)}>{(g, i) =>
                    <li><span class="mr-2 text-xs text-stone-500">{i() + 1}</span><strong>{g.name}</strong>{g.kana && <span class="ml-2 text-xs text-stone-500">{g.kana}</span>}</li>}
                  </For>
                </ul>
              </Show>
            </>
          }</For>
        </Show>
        <Show when={message()}><p role="alert">{message()}</p></Show>
      </Show>
    </article>
  );
}
