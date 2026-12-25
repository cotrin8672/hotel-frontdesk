import { createSignal, For, onMount, Show, type JSX } from "solid-js";

type Reservation = {
  id: string; reservation_no: string; booker_name: string | null; booker_kana: string | null; state: string;
  check_in: string; check_out: string; adults: number; children: number; arrival_time: string | null;
  parking: string; breakfast: string; dinner: string; version: number; rooms: string; room_type: string;
  guests_missing: boolean; cleaning: string; occupied: string;
  charge: number | null; paid: number;
};
type Cleaning = { id: number; number: string; room_type: string; booker_name: string | null; arrival_time: string | null };
type TodayData = { date: string; arrived: number; departed: number; vacant: number; reservations: Reservation[]; cleaning: Cleaning[] };

const tabs = ["到着", "出発", "滞在中"] as const;
type Tab = (typeof tabs)[number];
const [tab, setTab] = createSignal<Tab>("到着");

const md = (s: string) => `${Number(s.slice(5, 7))}/${Number(s.slice(8, 10))}`;
const nights = (from: string, to: string) => Math.max(0, Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86400000));
const guests = (r: Reservation) => `${(r.adults ?? 0) + (r.children ?? 0)}名`;
const displayName = (r: Reservation) => r.booker_name || r.booker_kana || "氏名未入力";
const yen = (n: number) => `${n.toLocaleString("ja-JP")}円`;
const due = (r: Reservation) => r.charge == null ? null : r.charge - r.paid;
const blocker = (r: Reservation, date: string) => {
  const reasons: string[] = [];
  if (r.guests_missing) reasons.push("宿泊者名を登録してください");
  if (r.cleaning) reasons.push(`${r.cleaning} の清掃が完了していません`);
  if (r.occupied) reasons.push(`${r.occupied} 前のお客様がチェックアウトしていません`);
  if (r.check_out && r.check_out <= date) reasons.push("出発予定日を過ぎています");
  return reasons.join("。");
};

function Segmented(p: { label: string; value: Tab; onChange: (v: Tab) => void; counts: Record<Tab, number | string> }) {
  return (
    <div class="inline-flex rounded-lg bg-stone-200/60 p-0.5" role="radiogroup" aria-label={p.label}>
      <For each={tabs}>{(t) => (
        <button type="button" role="radio" aria-checked={p.value === t} onClick={() => p.onChange(t)}
          class="flex items-center gap-1.5 rounded-md px-3 py-1 text-sm"
          classList={{ "bg-white font-medium text-stone-900 shadow-sm": p.value === t, "text-stone-500 hover:text-stone-800": p.value !== t }}>
          {t}
          <Show when={p.counts[t] !== undefined}><span class="text-xs text-stone-500 tabular-nums">{p.counts[t]}</span></Show>
        </button>
      )}</For>
    </div>
  );
}

const Empty = (p: { children: JSX.Element }) => (
  <p class="px-5 py-8 text-center text-sm text-stone-500">{p.children}</p>
);

const Flag = (p: { tone: "warn" | "info"; children: JSX.Element }) => (
  <span class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium"
    classList={{ "bg-amber-50 text-amber-800": p.tone === "warn", "bg-stone-100 text-stone-600": p.tone === "info" }}>{p.children}</span>
);

function Services(p: { r: Reservation }) {
  const items = () => [["駐車", p.r.parking], ["朝食", p.r.breakfast], ["夕食", p.r.dinner]] as const;
  return (
    <span class="inline-flex flex-wrap items-center gap-1">
      <For each={items()}>{([label, value]) => (
        <Show when={value === "YES" || value === "UNKNOWN"}>
          <span class="rounded px-1 py-0.5 text-[11px]"
            classList={{ "bg-stone-800 text-white": value === "YES", "bg-amber-50 text-amber-800": value === "UNKNOWN" }}>
            {label}{value === "UNKNOWN" ? " 未確認" : ""}
          </span>
        </Show>
      )}</For>
    </span>
  );
}

function Row(p: { name: string; rooms: string; lead: string; detail: string; services?: JSX.Element; flags?: JSX.Element; action?: JSX.Element; onOpen: () => void }) {
  const unnamed = p.name === "氏名未入力";
  return (
    <div class="flex items-center gap-4 px-5 py-3 hover:bg-stone-50/80">
      <div class="w-16 shrink-0 text-sm whitespace-nowrap text-stone-500 tabular-nums">{p.lead}</div>
      <div class="w-28 shrink-0">
        <Show when={p.rooms} fallback={<span class="text-sm font-normal text-stone-400">部屋未定</span>}><span class="text-lg font-semibold tabular-nums">{p.rooms}</span></Show>
      </div>
      <button type="button" class="min-w-0 flex-1 text-left" onClick={p.onOpen}>
        <span class="block truncate font-medium text-stone-900 hover:underline">
          {p.name}<Show when={!unnamed}><span class="ml-1 text-xs font-normal text-stone-500">様</span></Show>
        </span>
        <span class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs whitespace-nowrap text-stone-500">
          <span>{p.detail}</span>{p.services}{p.flags}
        </span>
      </button>
      <div class="w-36 shrink-0">{p.action}</div>
    </div>
  );
}

export default function Today(p: { login: string; expired: () => void; open: (id: string) => void }) {
  const [data, setData] = createSignal<TodayData>();
  const [busy, setBusy] = createSignal("");
  const [notice, setNotice] = createSignal("");
  const [error, setError] = createSignal("");
  const [loadError, setLoadError] = createSignal("");
  let seq = 0;
  const headers = () => ({ "X-Staff-ID": p.login });

  async function load() {
    const mine = ++seq;
    try {
      const res = await fetch("/api/today", { headers: headers(), signal: AbortSignal.timeout(10000) });
      if (res.status === 401) { p.expired(); return; }
      if (!res.ok) throw new Error();
      const next: TodayData = await res.json();
      if (mine !== seq) return;
      setData(next);
      setLoadError("");
    } catch {
      if (mine !== seq) return;
      setData(undefined);
      setLoadError("今日の受付を読み込めませんでした。再読み込みしてください。");
    }
  }
  onMount(() => void load());

  const reservations = () => data()?.reservations ?? [];
  const date = () => data()?.date ?? "";
  const arrivals = () => reservations().filter((r) => r.state === "confirmed" && r.check_in <= date())
    .sort((a, b) => (a.arrival_time || "99").localeCompare(b.arrival_time || "99"));
  const departures = () => reservations().filter((r) => r.state === "staying" && r.check_out <= date());
  const staying = () => reservations().filter((r) => r.state === "staying" && r.check_out > date());
  const counts = () => ({ 到着: arrivals().length, 出発: departures().length, 滞在中: staying().length });
  const tabCounts = () => data() ? counts() : { 到着: "—", 出発: "—", 滞在中: "—" };

  async function post(id: string, path: string, body: URLSearchParams | undefined, okMsg: string, conflictMsg: string) {
    if (busy()) return;
    setBusy(id);
    setNotice("");
    setError("");
    try {
      const res = await fetch(path, { method: "POST", headers: headers(), body, signal: AbortSignal.timeout(10000) });
      if (res.status === 401) { p.expired(); return; }
      if (res.status === 409) setError(conflictMsg);
      else if (res.status === 422) setError("条件を満たさないため処理できませんでした。最新の一覧を確認してください。");
      else if (!res.ok) throw new Error();
      else setNotice(okMsg);
      await load();
    } catch {
      setError("処理結果が不明です。最新の一覧を確認してください。");
      await load();
    } finally {
      setBusy("");
    }
  }
  const doCheckIn = (r: Reservation) => {
    if (!window.confirm(`${displayName(r)}様（${r.rooms || "部屋未定"}）をチェックインしますか？この操作は取り消せません。`)) return;
    void post(`in-${r.id}`, `/api/reservations/${r.id}/checkin`, new URLSearchParams({ version: String(r.version) }),
      `${displayName(r)}様をチェックインしました`, "ほかの人が更新しました。最新の一覧を確認してください。");
  };
  const doCheckOut = (r: Reservation) => {
    const u = due(r);
    if (!window.confirm(`${displayName(r)}様（${r.rooms || "部屋未定"}）をチェックアウトしますか？${u != null && u > 0 ? `未収が ${yen(u)} あります。` : ""}この操作は取り消せません。`)) return;
    void post(`out-${r.id}`, `/api/reservations/${r.id}/checkout`, new URLSearchParams({ version: String(r.version) }),
      `${displayName(r)}様をチェックアウトしました`, "ほかの人が更新しました。最新の一覧を確認してください。");
  };
  const doCleaned = (c: Cleaning) => {
    void post(`clean-${c.id}`, `/api/rooms/${c.id}/cleaned`, undefined, `${c.number}号室を清掃済みにしました`,
      `${c.number}号室は清掃済みです。最新の一覧を確認してください。`);
  };
  const reload = () => { setError(""); setLoadError(""); void load(); };

  return (
    <div class="flex flex-col gap-6 xl:flex-row xl:items-start">
      <div class="min-w-0 flex-1 space-y-4">
        <div class="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h1 class="text-xl font-bold">今日の受付</h1>
            <p class="mt-1 text-sm text-stone-500">
              到着 {data() ? `${data()!.arrived}/${data()!.arrived + arrivals().length}` : "—"}・出発 {data() ? `${data()!.departed}/${data()!.departed + departures().length}` : "—"}・今夜の空室 {data()?.vacant ?? "—"}
            </p>
          </div>
          <div class="flex items-center gap-2">
            <button type="button" class="btn" disabled={!!busy()} onClick={reload}>再読み込み</button>
            <Segmented label="一覧" value={tab()} onChange={setTab} counts={tabCounts()} />
          </div>
        </div>

        <Show when={notice()}><p role="status" class="rounded-lg bg-teal-50 p-3 text-sm text-teal-900">{notice()}</p></Show>
        <Show when={error()}><p role="alert" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-900">{error()}</p></Show>
        <Show when={loadError()}><p role="alert" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-900">{loadError()}</p></Show>

        <section class="panel divide-y divide-stone-100 overflow-hidden">
          <Show when={data()} fallback={<Show when={!loadError()}><Empty>読み込んでいます…</Empty></Show>}>
            <Show when={tab() === "到着"}>
              <For each={arrivals()} fallback={<Empty>本日の到着はすべて受付済みです</Empty>}>
                {(r) => {
                  const why = () => blocker(r, date());
                  return (
                    <Row name={displayName(r)} rooms={r.rooms} lead={r.arrival_time || "時刻未定"}
                      detail={`${nights(r.check_in, r.check_out)}泊・${guests(r)}・${r.room_type}`}
                      services={<Services r={r} />}
                      onOpen={() => p.open(String(r.id))}
                      flags={<>
                        <Show when={r.check_in < date()}><Flag tone="warn">{md(r.check_in)}到着予定を過ぎています</Flag></Show>
                        <Show when={r.cleaning}><Flag tone="warn">{r.cleaning} 清掃待ち</Flag></Show>
                        <Show when={r.occupied}><Flag tone="warn">{r.occupied} 前のお客様が滞在中</Flag></Show>
                        <Show when={due(r) !== null && due(r)! > 0}><Flag tone="info">未収 {yen(due(r)!)}</Flag></Show>
                      </>}
                      action={<>
                        <button type="button" class="btn-primary w-full" disabled={!!why() || !!busy()}
                          aria-describedby={why() ? `why-${r.id}` : undefined} onClick={() => doCheckIn(r)}>チェックイン</button>
                        <Show when={why()}><p id={`why-${r.id}`} class="mt-1 text-center text-[11px] leading-tight text-stone-500">{why()}</p></Show>
                      </>} />
                  );
                }}
              </For>
            </Show>
            <Show when={tab() === "出発"}>
              <For each={departures()} fallback={<Empty>本日の出発はすべて完了しました</Empty>}>
                {(r) => (
                  <Row name={displayName(r)} rooms={r.rooms} lead={`${md(r.check_in)}〜`}
                    detail={`${nights(r.check_in, r.check_out)}泊・${guests(r)}・${r.room_type}`}
                    services={<Services r={r} />}
                    onOpen={() => p.open(String(r.id))}
                    flags={<>
                      <Show when={r.check_out < date()}><Flag tone="warn">{md(r.check_out)}出発予定を過ぎています</Flag></Show>
                      <Show when={due(r) !== null && due(r)! > 0}><Flag tone="warn">未収 {yen(due(r)!)}</Flag></Show>
                      <Show when={due(r) !== null && due(r)! === 0}><Flag tone="info">精算済</Flag></Show>
                      <Show when={due(r) !== null && due(r)! < 0}><Flag tone="warn">過入金 {yen(-due(r)!)}</Flag></Show>
                    </>}
                    action={<button type="button" class="btn-primary w-full" disabled={!!busy()} onClick={() => doCheckOut(r)}>チェックアウト</button>} />
                )}
              </For>
            </Show>
            <Show when={tab() === "滞在中"}>
              <For each={staying()} fallback={<Empty>滞在中のお客様はいません</Empty>}>
                {(r) => (
                  <Row name={displayName(r)} rooms={r.rooms} lead={`〜${md(r.check_out)}`}
                    detail={`残り${nights(date(), r.check_out)}泊・${guests(r)}`}
                    services={<Services r={r} />}
                    flags={<Show when={due(r) !== null && due(r)! > 0}><Flag tone="info">未収 {yen(due(r)!)}</Flag></Show>}
                    onOpen={() => p.open(String(r.id))} />
                )}
              </For>
            </Show>
          </Show>
        </section>
      </div>

      <aside class="space-y-4 xl:w-[19rem] xl:shrink-0">
        <section class="panel">
          <h2 class="flex items-center justify-between px-4 pt-3 pb-2 text-sm font-semibold">
            清掃待ち<span class="text-stone-500">{data() ? data()!.cleaning.length : "—"}</span>
          </h2>
          <For each={data()?.cleaning ?? []} fallback={<Show when={data()}><p class="px-4 pb-4 text-sm text-stone-500">すべて清掃済みです</p></Show>}>
            {(c) => (
              <div class="flex items-center gap-3 border-t border-stone-100 px-4 py-2.5 text-sm">
                <span class="font-semibold tabular-nums">{c.number}</span>
                <span class="min-w-0 flex-1 truncate text-xs text-stone-500">
                  {c.booker_name ? `${c.arrival_time || ""} ${c.booker_name}様が到着予定` : c.room_type}
                </span>
                <button type="button" class="btn py-1" disabled={!!busy()} aria-label={`${c.number} 清掃完了を記録`} onClick={() => doCleaned(c)}>完了</button>
              </div>
            )}
          </For>
        </section>
      </aside>
    </div>
  );
}
