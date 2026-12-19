import { createSignal, For, Show } from "solid-js";
import { addDays, assignRoom, db, find, free, md, TODAY, weekday } from "../data";
import { Icon, openNo, openReservation, perform } from "../ui";

const DAYS = 14;
const START = addDays(TODAY, -2);
const days = Array.from({ length: DAYS }, (_, i) => addDays(START, i));
const idx = (d: string) => Math.round((Date.parse(d) - Date.parse(START)) / 86_400_000);
// A stay occupies the nights from check-in up to (not including) check-out.
const span = (from: string, to: string) => `${Math.max(idx(from), 0) + 2} / ${Math.min(idx(to), DAYS) + 2}`;
const visible = (from: string, to: string) => idx(to) > 0 && idx(from) < DAYS;

export default function Rooms() {
  const [placing, setPlacing] = createSignal<string>();
  const target = () => (placing() ? find(placing()!) : undefined);
  const candidates = () => (target() ? new Set(free(target()!.checkIn, target()!.checkOut, target()!.roomType, target()!.no).map((r) => r.no)) : undefined);
  const stays = (roomNo: string) => db.reservations.filter((r) => r.room === roomNo && !["取消", "下書き"].includes(r.state) && visible(r.checkIn, r.checkOut));
  const unassigned = () => db.reservations.filter((r) => !r.room && r.state === "確定").sort((a, b) => a.checkIn.localeCompare(b.checkIn));

  const place = (roomNo: string) => {
    const r = target()!;
    setPlacing(undefined);
    perform(`${r.name}様に${roomNo}号室を割り当てました`, () => assignRoom(r.no, roomNo));
  };

  return (
    <div class="space-y-4">
      <div class="flex items-center gap-4">
        <h1 class="text-xl font-bold">客室</h1>
        <div class="flex gap-3 text-xs text-stone-500">
          <span class="flex items-center gap-1.5"><span class="h-2.5 w-4 rounded-sm bg-stone-800" />滞在中</span>
          <span class="flex items-center gap-1.5"><span class="h-2.5 w-4 rounded-sm bg-white ring-1 ring-stone-400 ring-inset" />予約</span>
          <span class="flex items-center gap-1.5"><span class="h-2.5 w-4 rounded-sm bg-stone-200" />宿泊済</span>
          <span class="flex items-center gap-1.5"><span class="h-2.5 w-4 rounded-sm bg-[repeating-linear-gradient(45deg,#d6d3d1_0_3px,#fafaf9_3px_6px)]" />休止</span>
          <span class="flex items-center gap-1.5"><span class="h-2 w-2 rounded-full bg-amber-500" />清掃待ち</span>
        </div>
      </div>

      <Show when={unassigned().length}>
        <div class="flex flex-wrap items-center gap-2 rounded-xl border border-amber-200 bg-amber-50/60 px-4 py-2.5 text-sm">
          <span class="mr-1 font-medium text-amber-900">部屋未割当</span>
          <For each={unassigned()}>
            {(r) => (
              <button class="rounded-lg border px-2.5 py-1 text-xs"
                classList={{ "border-stone-900 bg-stone-900 text-white": placing() === r.no, "border-amber-200 bg-white hover:border-amber-400": placing() !== r.no }}
                onClick={() => setPlacing(placing() === r.no ? undefined : r.no)}>
                {r.name}・{md(r.checkIn)}〜{md(r.checkOut)}・{r.roomType}
              </button>
            )}
          </For>
          <span class="ml-auto text-xs text-amber-800">{placing() ? "空いている部屋の枠をクリックして割当" : "選ぶと割当できる部屋が表示されます"}</span>
        </div>
      </Show>

      <div class="panel overflow-x-auto">
        <div class="grid min-w-[60rem]" style={{ "grid-template-columns": `9rem repeat(${DAYS}, minmax(3.25rem, 1fr))` }}>
          <div class="sticky left-0 z-10 border-b border-stone-200 bg-white" />
          <For each={days}>
            {(d) => (
              <div class="border-b border-l border-stone-100 py-1.5 text-center text-xs tabular-nums"
                classList={{ "bg-stone-900 font-semibold text-white": d === TODAY, "text-rose-500": weekday(d) === "日" && d !== TODAY, "text-sky-600": weekday(d) === "土" && d !== TODAY }}>
                {Number(d.slice(8))}<span class="ml-0.5 text-[10px] opacity-70">{weekday(d)}</span>
              </div>
            )}
          </For>

          <For each={db.rooms}>
            {(rm, row) => {
              const dim = () => candidates() && !candidates()!.has(rm.no);
              return (
                <>
                  <div class="sticky left-0 z-10 flex items-center gap-2 border-b border-stone-100 bg-white px-3 py-2.5" classList={{ "opacity-40": dim() }} style={{ "grid-row": row() + 2, "grid-column": 1 }}>
                    <span class="font-semibold tabular-nums">{rm.no}</span>
                    <span class="truncate text-xs text-stone-500">{rm.type}</span>
                    <Show when={rm.housekeeping === "清掃待ち"}><span class="ml-auto h-2 w-2 shrink-0 rounded-full bg-amber-500" title="清掃待ち" /></Show>
                  </div>
                  <For each={days}>
                    {(d, i) => <div class="border-b border-l border-stone-100" classList={{ "bg-stone-50": d === TODAY, "opacity-40": dim() }} style={{ "grid-row": row() + 2, "grid-column": i() + 2 }} />}
                  </For>
                  <Show when={rm.blockedFrom && visible(rm.blockedFrom, rm.blockedUntil!)}>
                    <div class="z-[1] mx-0.5 my-1.5 flex items-center truncate rounded-md bg-[repeating-linear-gradient(45deg,#e7e5e4_0_4px,#fafaf9_4px_8px)] px-2 text-xs text-stone-500"
                      classList={{ "opacity-40": dim() }} style={{ "grid-row": row() + 2, "grid-column": span(rm.blockedFrom!, rm.blockedUntil!) }}>
                      休止：{rm.blockReason}
                    </div>
                  </Show>
                  <For each={stays(rm.no)}>
                    {(r) => (
                      <button
                        class="z-[1] mx-0.5 my-1.5 truncate rounded-md px-2 text-left text-xs"
                        classList={{
                          "bg-stone-800 text-white hover:bg-stone-700": r.state === "宿泊中",
                          "bg-white text-stone-800 ring-1 ring-stone-400 ring-inset hover:bg-stone-50": r.state === "確定",
                          "bg-stone-200 text-stone-500": r.state === "宿泊完了",
                          "outline-2 outline-offset-1 outline-teal-600": openNo() === r.no,
                          "opacity-40": dim(),
                        }}
                        style={{ "grid-row": row() + 2, "grid-column": span(r.checkIn, r.checkOut) }}
                        onClick={() => openReservation(r.no)}
                      >
                        <span class="font-medium">{r.name.split(" ")[0]}</span><span class="ml-1 opacity-60">{r.adults + r.children}名</span>
                      </button>
                    )}
                  </For>
                  <Show when={target() && candidates()!.has(rm.no) && visible(target()!.checkIn, target()!.checkOut)}>
                    <button class="z-[2] mx-0.5 my-1.5 flex items-center justify-center gap-1 rounded-md border-2 border-dashed border-teal-600 bg-teal-50 text-xs font-medium text-teal-800 hover:bg-teal-100"
                      style={{ "grid-row": row() + 2, "grid-column": span(target()!.checkIn, target()!.checkOut) }} onClick={() => place(rm.no)}>
                      <Icon name="plus" class="h-3 w-3" />{rm.no}に割当
                    </button>
                  </Show>
                </>
              );
            }}
          </For>
        </div>
      </div>
      <p class="text-xs text-stone-500">割当先には、その日程で空いている同じタイプの部屋だけが表示されます。下書きの予約は確定してから割り当てます。</p>
    </div>
  );
}
