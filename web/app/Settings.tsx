import { createSignal, For, Show } from "solid-js";
import DocumentSettings from "./DocumentSettings";

type Rate = { id: number; room_type: string; unit: "room" | "person"; amount: number; child_amount: number | null; weekdays: number[]; starts_on: string | null; ends_on: string | null };
type Method = { name: string; active: boolean };
type Data = { room_types: string[]; rates: Rate[]; methods: Method[] };
type Result = "ok" | "reload" | "invalid";

const WEEKDAYS: [string, string][] = [["1", "月"], ["2", "火"], ["3", "水"], ["4", "木"], ["5", "金"], ["6", "土"], ["7", "日"]];

function yen(n: number) { return `${n.toLocaleString("ja-JP")}円`; }

function condition(r: Rate) {
  const parts: string[] = [];
  const days = [...r.weekdays].sort((a, b) => a - b);
  if (days.length < 7) {
    const names = days.map(d => WEEKDAYS[d - 1]?.[1] ?? "").filter(Boolean);
    parts.push(`毎週 ${names.join("・")}`);
  }
  if (r.starts_on && r.ends_on) parts.push(`${String(r.starts_on).slice(0, 10)}〜${String(r.ends_on).slice(0, 10)}（当日含まない）`);
  return parts.length ? parts.join("／") : "基本";
}

function price(r: Rate) {
  if (r.unit === "room") return `1室 ${yen(r.amount)}`;
  return `1名 ${yen(r.amount)}${r.child_amount != null ? `・子ども ${yen(r.child_amount)}` : ""}`;
}

export default function Settings(p: { login: string; expired: () => void }) {
  const [data, setData] = createSignal<Data>({ room_types: [], rates: [], methods: [] });
  const [loaded, setLoaded] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [notice, setNotice] = createSignal("");
  const [errors, setErrors] = createSignal<Record<string, string>>({});
  const [unit, setUnit] = createSignal("room");
  const headers = { "X-Staff-ID": p.login };

  async function load() {
    setBusy(true);
    try {
      const res = await fetch("/api/settings", { headers, signal: AbortSignal.timeout(5000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      setData(await res.json());
      setLoaded(true);
    } catch {
      setNotice("読み込みに失敗しました。再読み込みしてください。");
    } finally {
      setBusy(false);
    }
  }
  void load();

  async function send(url: string, values?: URLSearchParams): Promise<Result> {
    setBusy(true);
    setNotice("");
    setErrors({});
    try {
      const res = await fetch(url, { method: "POST", headers, body: values, signal: AbortSignal.timeout(10000) });
      if (res.status === 401) { p.expired(); return "invalid"; }
      if (res.status === 422) {
        const body = await res.json().catch(() => ({}));
        setErrors(body && typeof body === "object" ? body : {});
        if (!Object.keys(body ?? {}).length) setNotice("入力内容を確認してください");
        return "invalid";
      }
      if (res.status === 409) { setNotice("すでに削除されていました"); return "reload"; }
      if (!res.ok) throw new Error();
      return "ok";
    } catch {
      setNotice("保存結果が不明です。再読み込みして確認してください。");
      return "invalid";
    } finally {
      setBusy(false);
    }
  }

  const types = () => [...new Set([...data().room_types, ...data().rates.map(r => r.room_type)])];
  const ratesOf = (type: string) => data().rates.filter(r => r.room_type === type);
  const alert = (key: string) => <Show when={errors()[key]}><p role="alert">{errors()[key]}</p></Show>;

  async function removeRate(rate: Rate) {
    if (busy()) return;
    if (!confirm(`${rate.room_type} の料金（${condition(rate)} ${price(rate)}）を削除しますか？\n登録済みの予約の金額は変わりません`)) return;
    if (await send(`/api/settings/rates/${rate.id}/remove`) !== "invalid") await load();
  }

  async function submitRate(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
    e.preventDefault();
    if (busy()) return;
    const form = e.currentTarget;
    const fd = new FormData(form);
    const values = new URLSearchParams();
    values.set("room_type", String(fd.get("room_type") ?? ""));
    values.set("unit", String(fd.get("unit") ?? ""));
    values.set("amount", String(fd.get("amount") ?? ""));
    const child = String(fd.get("child_amount") ?? "").trim();
    if (unit() === "person" && child !== "") values.set("child_amount", child);
    const days = fd.getAll("weekdays").map(String).sort();
    values.set("weekdays", days.join(","));
    values.set("starts_on", String(fd.get("starts_on") ?? ""));
    values.set("ends_on", String(fd.get("ends_on") ?? ""));
    if (await send("/api/settings/rates", values) === "ok") {
      form.reset();
      setUnit("room");
      await load();
    }
  }

  async function toggleMethod(m: Method) {
    if (busy()) return;
    if (await send("/api/settings/methods", new URLSearchParams({ name: m.name, active: m.active ? "false" : "true" })) !== "invalid") await load();
  }

  async function submitMethod(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
    e.preventDefault();
    if (busy()) return;
    const form = e.currentTarget;
    const name = String(new FormData(form).get("name") ?? "");
    if (await send("/api/settings/methods", new URLSearchParams({ name, active: "true" })) === "ok") {
      form.reset();
      await load();
    }
  }

  return (
    <>
      <h1>料金・帳票設定</h1>
      <Show when={notice()}><p role="alert">{notice()}</p></Show>
      <Show when={loaded()} fallback={<p>読み込み中…</p>}>
        <h2 class="mt-4">料金表</h2>
        <For each={types()}>{type =>
          <article class="mt-3">
            <h3>{type}</h3>
            <Show when={ratesOf(type).length} fallback={<p>未設定（予約ごとに手入力）</p>}>
              <For each={ratesOf(type)}>{rate =>
                <div class="flex flex-wrap items-center gap-3 border-b border-stone-100 py-2 last:border-0">
                  <span class="text-sm">{condition(rate)}</span>
                  <span class="ml-auto text-sm font-medium">{price(rate)}</span>
                  <button type="button" disabled={busy()} onClick={() => void removeRate(rate)}>削除</button>
                </div>
              }</For>
            </Show>
          </article>
        }</For>
        <article class="mt-4">
          <h2>料金を追加</h2>
          <form method="post" onSubmit={submitRate}>
            <fieldset disabled={busy()}>
              <div class="grid">
                <label>部屋タイプ
                  <select name="room_type" required>
                    <option value="">選択してください</option>
                    <For each={data().room_types}>{t => <option value={t}>{t}</option>}</For>
                  </select>
                  {alert("room_type")}
                </label>
                <label>単位
                  <select name="unit" onChange={e => setUnit(e.currentTarget.value)}>
                    <option value="room">1室あたり</option>
                    <option value="person">1名あたり</option>
                  </select>
                  {alert("unit")}
                </label>
                <label>金額（円）
                  <input name="amount" type="number" min="0" step="1" inputmode="numeric" required />
                  {alert("amount")}
                </label>
                <Show when={unit() === "person"}>
                  <label>子ども料金（円・空欄なら大人と同じ）
                    <input name="child_amount" type="number" min="0" step="1" inputmode="numeric" />
                    {alert("child_amount")}
                  </label>
                </Show>
                <div class="wide" role="group" aria-labelledby="weekdays-label">
                  <span id="weekdays-label" class="text-xs font-medium text-stone-600">曜日（未選択なら毎日）</span>
                  <div class="flex flex-wrap gap-3 pt-1">
                    <For each={WEEKDAYS}>{([value, label]) =>
                      <label class="flex items-center gap-1"><input type="checkbox" name="weekdays" value={value} />{label}</label>
                    }</For>
                  </div>
                  <Show when={errors().weekdays}><p role="alert">{errors().weekdays}</p></Show>
                </div>
                <label>開始日（任意）
                  <input type="date" name="starts_on" />
                  {alert("starts_on")}
                </label>
                <label>終了日（任意・当日を含まない）
                  <input type="date" name="ends_on" />
                  {alert("ends_on")}
                </label>
                <p class="wide text-xs text-stone-500">期間指定、曜日指定、基本の順に優先します。同じ条件なら新しい登録を使います。曜日は泊まる夜の曜日です。</p>
                <button class="btn-primary">料金を追加</button>
              </div>
            </fieldset>
          </form>
        </article>

        <h2 class="mt-6">支払方法</h2>
        <article class="mt-3">
          <For each={data().methods} fallback={<p>未登録です</p>}>{m =>
            <div class="flex flex-wrap items-center gap-3 border-b border-stone-100 py-2 last:border-0">
              <span class="text-sm">{m.name}</span>
              <span class="ml-auto text-xs text-stone-500">{m.active ? "使用中" : "使用しない"}</span>
              <button type="button" disabled={busy()} onClick={() => void toggleMethod(m)}>{m.active ? "使わない" : "使う"}</button>
            </div>
          }</For>
          <form method="post" onSubmit={submitMethod} class="mt-3">
            <fieldset disabled={busy()}>
              <div class="grid">
                <label>支払方法を追加
                  <input name="name" required maxlength={40} autocomplete="off" />
                  {alert("name")}
                </label>
                <button class="btn-primary">追加する</button>
              </div>
            </fieldset>
          </form>
        </article>
      </Show>
      <DocumentSettings login={p.login} expired={p.expired} />
    </>
  );
}
