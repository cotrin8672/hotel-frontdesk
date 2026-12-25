import { createEffect, createSignal, For, Show } from "solid-js";

type Entry = { version: number; at: string; staff: string; reason: string; changes: string[] };
const time = new Intl.DateTimeFormat("en-US", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: "Asia/Tokyo" });
function fmt(at: string) {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return at;
  const p = time.formatToParts(d);
  const v = (t: string) => p.find(x => x.type === t)?.value ?? "";
  return `${v("month")}/${v("day")} ${v("hour")}:${v("minute")}`;
}

export default function History(p: { id: string; version: number; login: string; expired: () => void }) {
  const [entries, setEntries] = createSignal<Entry[]>([]);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const [expanded, setExpanded] = createSignal(false);
  let seq = 0;

  async function load() {
    const id = p.id;
    const my = ++seq;
    setBusy(true);
    setError("");
    setEntries([]);
    setExpanded(false);
    try {
      const res = await fetch(`/api/reservations/${encodeURIComponent(id)}/history`, {
        headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(8000),
      });
      if (my !== seq) return;
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      const data = await res.json() as Entry[];
      if (my !== seq) return;
      setEntries(data);
    } catch {
      if (my !== seq) return;
      setEntries([]);
      setError("履歴を読み込めません。再読み込みしてください。");
    } finally {
      if (my === seq) setBusy(false);
    }
  }

  createEffect(() => {
    p.id;
    p.version;
    void load();
  });

  const shown = () => (expanded() ? entries() : entries().slice(0, 5));
  return (
    <article class="mt-3">
      <header><h3>履歴</h3></header>
      <Show when={error()}>
        <p role="alert">{error()}<button onClick={() => void load()}>再読み込み</button></p>
      </Show>
      <Show when={!error() && !entries().length && !busy()}>
        <p class="text-xs text-stone-500">履歴はありません</p>
      </Show>
      <ol class="space-y-3 border-l border-stone-200 pl-4 text-sm">
        <For each={shown()}>
          {(h) => (
            <li class="relative">
              <span class="absolute top-1.5 -left-[21px] h-2 w-2 rounded-full bg-stone-300" />
              <p>{h.reason}</p>
              <For each={h.changes}>{(c) => <p class="text-xs text-stone-600">{c}</p>}</For>
              <p class="text-xs text-stone-500">{fmt(h.at)}・{h.staff}</p>
            </li>
          )}
        </For>
      </ol>
      <Show when={!expanded() && entries().length > 5}>
        <button onClick={() => setExpanded(true)}>すべて表示（{entries().length}件）</button>
      </Show>
    </article>
  );
}
