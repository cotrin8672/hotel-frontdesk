import { createMemo, createSignal, For } from "solid-js";
import { balance, db, md, nights, TODAY, weekday, yen, type Reservation } from "../data";
import { Empty, Icon, openNo, openReservation, Segmented, Services, StateBadge } from "../ui";

const views = ["今後", "宿泊中", "下書き", "すべて"] as const;
type View = (typeof views)[number];
// Module-level so the filter and query survive navigating away and back.
const [view, setView] = createSignal<View>("今後");
const [query, setQuery] = createSignal("");

const inView = (r: Reservation, v: View) =>
  v === "すべて" || (v === "今後" ? r.state === "宿泊中" || (["確定", "下書き"].includes(r.state) && r.checkOut >= TODAY) : r.state === v);
const norm = (s: string) => s.normalize("NFKC").replace(/[\s-]/g, "").toLowerCase();

const cols = "grid-cols-[3.5rem_minmax(9rem,1.4fr)_7.5rem_minmax(6rem,1fr)_9.5rem_5.5rem_4.5rem]";

export default function Reservations() {
  const rows = createMemo(() => {
    const q = norm(query());
    return db.reservations
      .filter((r) => inView(r, view()) && (!q || norm(r.no + r.name + r.kana + r.phone).includes(q)))
      .sort((a, b) => a.checkIn.localeCompare(b.checkIn) || a.no.localeCompare(b.no));
  });
  const groups = createMemo(() => {
    const map = new Map<string, Reservation[]>();
    for (const r of rows()) map.set(r.checkIn, [...(map.get(r.checkIn) ?? []), r]);
    return [...map.entries()];
  });

  return (
    <div class="space-y-4">
      <div class="flex items-center gap-3">
        <h1 class="mr-2 text-xl font-bold">予約</h1>
        <Segmented label="表示" options={views} value={view()} onChange={setView}
          counts={Object.fromEntries(views.map((v) => [v, db.reservations.filter((r) => inView(r, v)).length]))} />
        <div class="relative ml-auto w-72">
          <Icon name="search" class="pointer-events-none absolute top-2 left-2.5 h-4 w-4 text-stone-500" />
          <input class="field pl-8" placeholder="この一覧を絞り込み" aria-label="予約一覧を絞り込み" value={query()} onInput={(e) => setQuery(e.currentTarget.value)} />
        </div>
      </div>

      <div class="panel overflow-x-auto">
        <div class="min-w-[50rem]">
        <div class={`grid ${cols} gap-4 border-b border-stone-200 px-5 py-2 text-xs font-medium text-stone-500`}>
          <span>部屋</span><span>お客様</span><span>日程</span><span>人数・タイプ</span><span>依頼事項</span><span class="text-right">未収</span><span>状態</span>
        </div>
        <For each={groups()} fallback={<Empty>該当する予約はありません</Empty>}>
          {([date, list]) => (
            <div>
              <div class="bg-stone-50 px-5 py-1.5 text-xs font-medium text-stone-500">
                {md(date)}（{weekday(date)}）到着{date === TODAY ? "　今日" : ""}<span class="ml-2 text-stone-500">{list.length}件</span>
              </div>
              <For each={list}>
                {(r) => (
                  <button
                    class={`grid w-full ${cols} items-center gap-4 border-t border-stone-100 px-5 py-2.5 text-left text-sm hover:bg-stone-50`}
                    classList={{ "text-stone-500": r.state === "取消" || r.state === "宿泊完了", "bg-teal-50/60": openNo() === r.no }}
                    onClick={() => openReservation(r.no)}
                  >
                    <span class="font-semibold tabular-nums">{r.room ?? <span class="text-xs font-medium text-amber-700">未割当</span>}</span>
                    <span class="min-w-0">
                      <span class="block truncate font-medium">{r.name}</span>
                      <span class="block truncate text-xs text-stone-500">{r.kana}　{r.phone || "連絡先なし"}</span>
                    </span>
                    <span class="tabular-nums">{md(r.checkIn)}–{md(r.checkOut)}<span class="ml-1.5 text-xs text-stone-500">{nights(r.checkIn, r.checkOut)}泊</span></span>
                    <span class="truncate">{r.adults + r.children}名<span class="ml-1.5 text-xs text-stone-500">{r.roomType}</span></span>
                    <Services r={r} />
                    <span class="text-right tabular-nums">{balance(r) > 0 && r.state !== "取消" ? yen(balance(r)) : <span class="text-stone-400">—</span>}</span>
                    <span><StateBadge state={r.state} /></span>
                  </button>
                )}
              </For>
            </div>
          )}
        </For>
        </div>
      </div>
    </div>
  );
}
