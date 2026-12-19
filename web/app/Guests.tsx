import { createSignal, For, Show } from "solid-js";
import type { Draft } from "./DraftForm";

type Guest = { name: string; kana: string };

export default function Guests(p: { draft: Draft; login: string; updated: (d: Draft) => void; expired: () => void }) {
  const [editing, setEditing] = createSignal(false);
  const [rows, setRows] = createSignal<Guest[]>([]);
  const [message, setMessage] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  // Version seen when editing began; other actions on this screen may refresh p.draft meanwhile.
  const [base, setBase] = createSignal(0);
  const canEdit = () => p.draft.state === "draft" || p.draft.state === "confirmed";

  function openEditor() {
    setMessage("");
    setBase(p.draft.version);
    const initial = (p.draft.guests ?? []).map(g => ({ name: g.name, kana: g.kana }));
    setRows(initial.length ? initial : [{ name: "", kana: "" }]);
    setEditing(true);
  }
  function change(index: number, key: keyof Guest, value: string) {
    setRows(all => all.map((g, i) => i === index ? { ...g, [key]: value } : g));
  }
  async function save() {
    if (busy()) return;
    const guests = rows().filter(g => g.name.trim() || g.kana.trim())
      .map(g => ({ name: g.name.trim(), kana: g.kana.trim() }));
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
        return setMessage("別の担当者が更新しました。最新の宿泊者名を確認してから、必要なら再度編集してください。");
      }
      if (res.status === 422) return setMessage("保存できません。予約の状態（下書き・確定のみ編集可）と、氏名・フリガナ（各100文字・30名まで）を確認してください");
      if (!res.ok) throw new Error();
      p.updated(await res.json());
      setEditing(false);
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
            <For each={rows()}>{(row, i) =>
              <div class="grid mb-2">
                <label>氏名<span class="sr-only">{i() + 1}名目</span>
                  <input value={row.name} maxlength={100} placeholder={`宿泊者${i() + 1} 氏名`} onInput={e => change(i(), "name", e.currentTarget.value)} /></label>
                <label>フリガナ（任意）
                  <input value={row.kana} maxlength={100} placeholder="カタカナ" onInput={e => change(i(), "kana", e.currentTarget.value)} /></label>
                <Show when={rows().length > 1}><button type="button" class="self-end" onClick={() => setRows(all => all.filter((_, j) => j !== i()))}>この行を削除</button></Show>
              </div>
            }</For>
            <Show when={message()}><p role="alert">{message()}</p></Show>
            <nav>
              <button type="button" onClick={() => setRows(all => [...all, { name: "", kana: "" }])}>＋ 宿泊者を追加</button>
              <button type="button" onClick={() => { setEditing(false); setMessage(""); }}>キャンセル</button>
              <button class="btn-primary">宿泊者名を保存</button>
            </nav>
          </fieldset>
        </form>
      }>
        <Show when={(p.draft.guests ?? []).length} fallback={<p class="text-sm text-stone-500">まだ登録されていません。チェックイン前に登録が必要です。</p>}>
          <ul class="space-y-1 text-sm">
            <For each={p.draft.guests}>{(g, i) =>
              <li><span class="mr-2 text-xs text-stone-500">{i() + 1}</span><strong>{g.name}</strong>{g.kana && <span class="ml-2 text-xs text-stone-500">{g.kana}</span>}</li>}
            </For>
          </ul>
        </Show>
        <Show when={message()}><p role="alert">{message()}</p></Show>
      </Show>
    </article>
  );
}
