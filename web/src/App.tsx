import { createMemo, createSignal, For, Match, onCleanup, onMount, Show, Switch } from "solid-js";
import { db, inbox, md } from "./data";
import { go, Icon, Kbd, openNo, openReservation, StateBadge, Toasts } from "./ui";
import Today from "./screens/Today";
import Reservations from "./screens/Reservations";
import Rooms from "./screens/Rooms";
import Intake from "./screens/Intake";
import Booking from "./screens/Booking";
import ReservationPanel from "./screens/ReservationPanel";

const nav = [
  { path: "today", label: "今日", icon: "today" },
  { path: "reservations", label: "予約", icon: "list" },
  { path: "rooms", label: "客室", icon: "rooms" },
  { path: "intake", label: "取込", icon: "inbox" },
] as const;

const parse = () => location.hash.replace(/^#\/?/, "").split("/");
const norm = (s: string) => s.normalize("NFKC").replace(/[\s-]/g, "").toLowerCase();
const typing = (e: KeyboardEvent) => e.target instanceof HTMLElement && e.target.closest("input, textarea, select, [contenteditable]");

function GlobalSearch() {
  let input!: HTMLInputElement;
  const [q, setQ] = createSignal("");
  const [active, setActive] = createSignal(0);
  const [open, setOpen] = createSignal(false);
  const results = createMemo(() => {
    const n = norm(q());
    if (!n) return [];
    return db.reservations.filter((r) => norm(r.no + r.name + r.kana + r.phone + (r.room ?? "")).includes(n));
  });
  const shown = () => results().slice(0, 8);
  const pick = (no: string) => {
    openReservation(no);
    setQ("");
    input.blur();
  };
  const onKey = (e: KeyboardEvent) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "k") { e.preventDefault(); input.focus(); input.select(); }
    else if (e.key === "/" && !typing(e)) { e.preventDefault(); input.focus(); }
    else if (e.key.toLowerCase() === "n" && !typing(e) && !e.ctrlKey && !e.metaKey && !e.altKey && !openNo() && !document.querySelector("dialog[open]")) go("new");
  };
  onMount(() => window.addEventListener("keydown", onKey));
  onCleanup(() => window.removeEventListener("keydown", onKey));

  return (
    <div class="relative w-full max-w-lg">
      <Icon name="search" class="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-stone-500" />
      <input
        ref={input}
        class="field rounded-xl py-2 pl-9"
        placeholder="お客様を探す（氏名・フリガナ・電話・部屋番号）"
        aria-label="予約を検索" role="combobox" aria-expanded={open() && !!q()} aria-controls="search-results"
        value={q()}
        onInput={(e) => { setQ(e.currentTarget.value); setActive(0); }}
        onFocus={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 120)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") { e.preventDefault(); setActive((a) => Math.min(a + 1, shown().length - 1)); }
          if (e.key === "ArrowUp") { e.preventDefault(); setActive((a) => Math.max(a - 1, 0)); }
          if (e.key === "Enter" && q()) { if (shown()[active()]) pick(shown()[active()].no); else { setQ(""); input.blur(); go("new"); } }
          // Escape here only clears the search; it must not also close an open reservation panel.
          if (e.key === "Escape") { e.stopPropagation(); setQ(""); input.blur(); }
        }}
      />
      <span class="pointer-events-none absolute top-2.5 right-3 flex gap-1"><Kbd>Ctrl</Kbd><Kbd>K</Kbd></span>
      <Show when={open() && q()}>
        <div id="search-results" role="listbox" class="absolute z-40 mt-1.5 w-full overflow-hidden rounded-xl border border-stone-200 bg-white py-1 shadow-xl">
          <For each={shown()} fallback={<p class="px-4 py-3 text-sm text-stone-600">一致する予約はありません。Enter で新規予約を作成します。</p>}>
            {(r, i) => (
              <button role="option" aria-selected={active() === i()} class="flex w-full items-center gap-3 px-4 py-2 text-left text-sm"
                classList={{ "bg-stone-100": active() === i() }} onMouseEnter={() => setActive(i())} onMouseDown={() => pick(r.no)}>
                <span class="w-9 font-semibold tabular-nums">{r.room ?? "—"}</span>
                <span class="font-medium">{r.name}</span>
                <span class="text-xs text-stone-500">{r.kana}</span>
                <span class="ml-auto text-xs text-stone-500 tabular-nums">{md(r.checkIn)}–{md(r.checkOut)}</span>
                <StateBadge state={r.state} />
              </button>
            )}
          </For>
          <Show when={results().length > shown().length}>
            <p class="border-t border-stone-100 px-4 py-2 text-xs text-stone-600">他 {results().length - shown().length} 件。もう少し入力して絞り込んでください</p>
          </Show>
        </div>
      </Show>
    </div>
  );
}

export default function App() {
  const [route, setRoute] = createSignal(parse());
  const onHash = () => setRoute(parse());
  window.addEventListener("hashchange", onHash);
  onCleanup(() => window.removeEventListener("hashchange", onHash));
  const page = () => route()[0] || "today";

  return (
    <div class="flex min-h-screen">
      <aside class="sticky top-0 flex h-screen w-48 shrink-0 flex-col border-r border-stone-200 bg-white px-3 py-4">
        <div class="mb-5 px-2">
          <p class="text-sm font-bold">ホテル架空館</p>
          <p class="text-xs text-stone-500">フロント</p>
        </div>
        <a href="#/new" class="btn-primary mb-4 justify-between py-2" aria-current={page() === "new" ? "page" : undefined}>
          <span class="flex items-center gap-1.5"><Icon name="plus" />新規予約</span><kbd class="rounded bg-white/20 px-1 text-[10px]">N</kbd>
        </a>
        <nav class="space-y-0.5" aria-label="メイン">
          <For each={nav}>
            {(n) => (
              <a href={`#/${n.path}`} aria-current={page() === n.path ? "page" : undefined}
                class="flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-sm"
                classList={{ "bg-stone-100 font-medium text-stone-900": page() === n.path, "text-stone-500 hover:bg-stone-50 hover:text-stone-800": page() !== n.path }}>
                <Icon name={n.icon} />{n.label}
                <Show when={n.path === "intake" && inbox.items.length}>
                  <span class="ml-auto rounded-full bg-amber-100 px-1.5 text-xs font-medium text-amber-800 tabular-nums">{inbox.items.length}</span>
                </Show>
              </a>
            )}
          </For>
        </nav>
        <div class="mt-auto space-y-3">
          <p class="rounded-lg bg-amber-50 p-2.5 text-[11px] leading-relaxed text-amber-800">モックアップ。データは架空で、操作はこのタブの中だけで反映されます（再読み込みで元に戻ります）。</p>
          <p class="px-2 text-xs text-stone-500">架空 一郎（受付）</p>
        </div>
      </aside>

      <div class="min-w-0 flex-1">
        <header class="sticky top-0 z-20 flex items-center gap-4 border-b border-stone-200 bg-stone-50/90 px-8 py-3 backdrop-blur">
          <GlobalSearch />
          <p class="ml-auto text-sm text-stone-500">2026年12月12日（土）</p>
        </header>
        <main class="px-8 py-6">
          <Switch fallback={<Today />}>
            <Match when={page() === "today"}><Today /></Match>
            <Match when={page() === "reservations"}><Reservations /></Match>
            <Match when={page() === "rooms"}><Rooms /></Match>
            <Match when={page() === "new"}><Booking /></Match>
            <Match when={page() === "intake"}><Intake id={route()[1] ?? ""} /></Match>
          </Switch>
        </main>
      </div>
      <ReservationPanel />
      <Toasts />
    </div>
  );
}
