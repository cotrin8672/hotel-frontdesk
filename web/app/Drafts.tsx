import { createEffect, createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { choices, Detail, DraftForm, type Draft } from "./DraftForm";
import StayActions, { stateLabel } from "./StayActions";
import Guests from "./Guests";
import History from "./History";
import Billing from "./Billing";
import Documents from "./Documents";

type Row = Pick<Draft, "id" | "reservation_no" | "booker_name" | "booker_kana" | "check_in" | "check_out" | "adults" | "children">
  & { room_type: string; room_count: number; total: number; state: string; version: number; parking: string; breakfast: string; dinner: string; updated_at: string };
const today = () => new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tokyo" }).format(new Date());

export default function Drafts(p: { login: string; expired: () => void }) {
  const [rows, setRows] = createSignal<Row[]>([]);
  const [draft, setDraft] = createSignal<Draft>();
  const [editing, setEditing] = createSignal(false);
  const [guestEditing, setGuestEditing] = createSignal(false);
  const [billingEditing, setBillingEditing] = createSignal(false);
  const [pending, setPending] = createSignal<string>();
  const dirty = () => editing() || guestEditing() || billingEditing();
  const [latest, setLatest] = createSignal<Draft>();
  const [offset, setOffset] = createSignal(0);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const [issues, setIssues] = createSignal<Record<string,string>>({});
  let filters = new URLSearchParams({ state: "all" });
  const total = () => rows()[0]?.total ?? 0;
  function open(d?: Draft, edit = false) {
    setDraft(d);
    setEditing(edit);
    setLatest(undefined);
    setIssues({});
    setError("");
  }

  async function request(path: string, method: string, accept: (res: Response) => Promise<void>, body?: URLSearchParams) {
    if (busy()) return;
    setBusy(true);
    setError("");
    setIssues({});
    try {
      const res = await fetch(`/api/reservations${path}`, {
        method, body, headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(10000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 422) {
        const problems = await res.json();
        setIssues(problems);
        setError(problems.from ?? problems.version ?? problems.missing ?? "入力内容を確認してください");
      } else if (res.status === 409) {
        if (method === "PATCH") {
          setLatest(await res.json());
          setError("保存内容が更新されました。最新版を確認してください。");
        } else {
          open(await res.json());
          setError("最新版に更新しました。内容を確認してから再度Excelを出力してください。");
        }
      } else if (!res.ok) throw new Error();
      else await accept(res);
    } catch {
      setError(body ? "保存結果が不明です。再送せず、一覧の「すべて」で保存内容を確認してください。" :
        path.includes("/xlsx") ? "Excelを出力できません。様式と接続を確認してください。" : "読み込めませんでした。再度お試しください。");
    } finally {
      setBusy(false);
    }
  }
  const list = (page = 0) => request(`?${filters}&offset=${page}`, "GET", async res => {
    setRows(await res.json());
    setOffset(page);
    open();
  });
  const updated = (next: Draft) => setDraft(cur =>
    // 宿泊者名の保存などの遅れた応答で draft の版だけが新しくなると、古い入力内容が競合検出なしで上書き保存されるため。
    !editing() && cur && String(next.id) === String(cur.id) && next.version >= cur.version ? next : cur);
  const save = (body: URLSearchParams) => {
    const d = draft();
    void request(d ? `/${d.id}` : "", d ? "PATCH" : "POST", async res => open(await res.json()), body);
  };
  const download = (d: Draft) => request(`/${d.id}/xlsx?version=${d.version}`, "GET", async res => {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(await res.blob());
    a.download = `${d.reservation_no}.xlsx`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });
  const startNew = (e: Event) => {
    if (dirty() && !confirm("未保存の入力を破棄して新規予約を作成しますか？")) {
      e.preventDefault();
      return;
    }
    setPending("new");
  };
  const openById = (e: Event) => {
    const id = (e as CustomEvent<string>).detail;
    if (dirty() && !confirm("未保存の入力を破棄してこの予約を開きますか？")) {
      e.preventDefault();
      return;
    }
    setPending(id);
  };
  createEffect(() => {
    const id = pending();
    if (!id || busy()) return;
    setPending(undefined);
    if (id === "new") {
      open(undefined, false);
      queueMicrotask(() => open(undefined, true));
    } else void request(`/${id}`, "GET", async res => open(await res.json()));
  });
  onMount(() => { void list(); window.addEventListener("frontdesk:new", startNew); window.addEventListener("frontdesk:open", openById); });
  onCleanup(() => { window.removeEventListener("frontdesk:new", startNew); window.removeEventListener("frontdesk:open", openById); });
  return (
    <fieldset disabled={busy()} aria-busy={busy()}>
      <Show when={error()}><p role="alert">{error()}</p></Show>
      <Show when={busy()}><span class="loading" role="status">処理中…</span></Show>
      <div hidden={!!draft() || editing()}>
        <header><h2>予約一覧 <small>{total()}件</small></h2><button onClick={() => open(undefined, true)}>＋ 新規予約</button></header>
        <form class="filters" onSubmit={e => {
          e.preventDefault();
          const f = new FormData(e.currentTarget);
          filters = new URLSearchParams();
          f.forEach((v,k) => filters.set(k, String(v)));
          if (filters.get("from")) filters.set("sort", "date");
          setRows([]);
          setOffset(0);
          void list();
        }}>
          <label>予約番号・氏名・カナ・電話<input name="q" type="search" autocomplete="off" /></label>
          <label>到着日から<input name="from" type="date" /></label>
          <label>到着日まで<input name="to" type="date" /></label>
          <label>状態<select name="state">
            <option value="all">すべて</option><option value="draft">下書き</option><option value="confirmed">確定</option>
            <option value="staying">宿泊中</option><option value="completed">宿泊完了</option><option value="cancelled">取消</option>
          </select></label>
          <button>検索</button>
          <For each={["本日到着", "今後の予約", "すべて"]}>{(label,i) =>
            <button type="button" onClick={e => {
              const form = e.currentTarget.form!;
              if (i() === 2) form.reset();
              const date = i() === 2 ? "" : today();
              form.querySelector<HTMLInputElement>('[name="from"]')!.value = date;
              form.querySelector<HTMLInputElement>('[name="to"]')!.value = i() === 0 ? date : "";
              form.requestSubmit();
            }}>{label}</button>}
          </For>
        </form>
        <Show when={!busy() && !error() && !rows().length}><p>該当する予約はありません。</p></Show>
        <Show when={rows().length > 0}><div class="columns row-labels">
          <span>予約番号</span><span>予約者</span><span>到着 〜 出発</span><span>部屋・人数</span><span>駐車 / 朝食 / 夕食</span><span>最終更新</span>
        </div></Show>
        <For each={rows()}>{row =>
          <button class="columns row" onClick={() => void request(`/${row.id}`, "GET", async res => open(await res.json()))}>
            <span>{row.reservation_no}</span><strong>{row.booker_name || row.booker_kana || "氏名未入力"}<small>{stateLabel[row.state] ?? row.state}</small></strong>
            <span>{row.check_in ?? "未定"} 〜 {row.check_out ?? "未定"}</span>
            <span>{row.room_type || "部屋未定"}{row.room_count >= 2 ? `・${row.room_count}室` : ""}<small>大人 {row.adults ?? "—"} / 子 {row.children ?? "—"}</small></span>
            <span class="services">
              <For each={[row.parking, row.breakfast, row.dinner]}>{(value, i) =>
                <span data-value={value}>{["駐","朝","夕"][i()]} {choices[value]}</span>}
              </For>
            </span>
            <time datetime={row.updated_at}>{new Date(row.updated_at).toLocaleString("ja-JP",{timeZone:"Asia/Tokyo",month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit"})}</time>
          </button>}
        </For>
        <nav>
          <Show when={offset() > 0}><button onClick={() => void list(offset()-50)}>前の50件</button></Show>
          <Show when={offset()+50 < total()}><button onClick={() => void list(offset()+50)}>次の50件</button></Show>
        </nav>
      </div>
      <Show when={draft() || editing()}>
        <header><h2>{draft() ? `${draft()!.reservation_no} · ${stateLabel[(latest() ?? draft()!).state]}` : "新規予約"}</h2>
          <button onClick={() => {
            if (!dirty() || confirm("未保存の入力を破棄して一覧に戻りますか？")) void list(offset());
          }}>一覧へ</button>
        </header>
        <Show when={editing()} fallback={
          <Show when={draft()?.id} keyed>{id => {
            const d = () => draft()!;
            return <>
              <Detail draft={d()} />
              <fieldset disabled={guestEditing()}>
                <Show when={guestEditing()}><p class="text-xs text-stone-500">宿泊者名を保存またはキャンセルすると、予約の操作ができます。</p></Show>
                <StayActions draft={d()} login={p.login} expired={p.expired} updated={updated} />
              </fieldset>
              <Guests draft={d()} login={p.login} expired={p.expired} updated={updated} onEditing={setGuestEditing} />
              <Billing draft={d()} login={p.login} expired={p.expired} updated={updated} onEditing={setBillingEditing} />
              <Documents draft={d()} login={p.login} expired={p.expired} updated={updated} />
              <History id={id} version={d().version} login={p.login} expired={p.expired} />
              <nav class="mt-3"><Show when={["draft", "confirmed", "staying"].includes(d().state)}><button onClick={() => {
                if (!dirty() || confirm("未保存の入力を破棄して編集しますか？")) open(d(), true);
              }}>編集</button></Show>
                <button onClick={() => void download(d())}>Excel出力（架空様式）</button></nav>
              <Show when={d().state !== "draft"}><button onClick={() => {
                if (!dirty() || confirm("未保存の入力を破棄して一覧に戻りますか？")) void list(offset());
              }}>一覧へ戻る</button></Show>
            </>;
          }}</Show>
        }>
          <DraftForm initial={draft()} latest={latest()} issues={issues()} save={save} reopen={open} />
        </Show>
      </Show>
    </fieldset>
  );
}
