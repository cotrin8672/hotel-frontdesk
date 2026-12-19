import { createSignal, For, Show, type JSX } from "solid-js";
import { assignRoom, balance, checkIn, checkInBlocker, checkOut, db, free, inbox, markCleaned, md, nights, room, TODAY, yen, type Reservation } from "../data";
import { Empty, Icon, openReservation, perform, Segmented, Services } from "../ui";

const tabs = ["到着", "出発", "滞在中"] as const;
type Tab = (typeof tabs)[number];
const [tab, setTab] = createSignal<Tab>("到着");

const guests = (r: Reservation) => `${r.adults + r.children}名`;

/** Inline room picker limited to rooms that are free for the whole stay. */
function RoomCell(p: { r: Reservation }) {
  return (
    <Show when={p.r.room} fallback={
      <select class="field w-28 border-amber-300 bg-amber-50 py-1 text-amber-900" aria-label={`${p.r.name}様の部屋を割当`}
        onChange={(e) => { const no = e.currentTarget.value; perform(`${p.r.name}様に${no}号室を割り当てました`, () => assignRoom(p.r.no, no)); }}>
        <option value="">部屋を割当</option>
        <For each={free(p.r.checkIn, p.r.checkOut, p.r.roomType, p.r.no)}>{(rm) => <option value={rm.no}>{rm.no}</option>}</For>
      </select>
    }>
      <span class="text-lg font-semibold tabular-nums">{p.r.room}</span>
    </Show>
  );
}

function Row(p: { r: Reservation; lead: JSX.Element; detail: JSX.Element; flags?: JSX.Element; action?: JSX.Element }) {
  return (
    <div class="flex items-center gap-4 px-5 py-3 hover:bg-stone-50/80">
      <div class="w-16 shrink-0 text-sm whitespace-nowrap text-stone-500 tabular-nums">{p.lead}</div>
      <div class="w-28 shrink-0"><RoomCell r={p.r} /></div>
      <button class="min-w-0 flex-1 text-left" onClick={() => openReservation(p.r.no)}>
        <span class="block truncate font-medium text-stone-900 hover:underline">{p.r.name}<span class="ml-1 text-xs font-normal text-stone-500">様</span></span>
        <span class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs whitespace-nowrap text-stone-500">{p.detail}<Services r={p.r} />{p.flags}</span>
      </button>
      <div class="w-36 shrink-0">{p.action}</div>
    </div>
  );
}

const Flag = (p: { tone: "warn" | "info"; children: JSX.Element }) => (
  <span class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium"
    classList={{ "bg-amber-50 text-amber-800": p.tone === "warn", "bg-stone-100 text-stone-600": p.tone === "info" }}>{p.children}</span>
);

export default function Today() {
  const arrivals = () => db.reservations.filter((r) => r.checkIn === TODAY && r.state === "確定").sort((a, b) => (a.arrival || "99").localeCompare(b.arrival || "99"));
  const departures = () => db.reservations.filter((r) => r.checkOut <= TODAY && r.state === "宿泊中");
  const staying = () => db.reservations.filter((r) => r.state === "宿泊中" && r.checkOut > TODAY);
  const arrivedToday = () => db.reservations.filter((r) => r.checkIn === TODAY && r.state === "宿泊中").length;
  const departedToday = () => db.reservations.filter((r) => r.checkOut === TODAY && r.state === "宿泊完了").length;
  const dirty = () => db.rooms.filter((r) => r.housekeeping === "清掃待ち");
  const sellable = () => free(TODAY, "2026-12-13").length - arrivals().filter((r) => !r.room).length;

  const doCheckIn = (r: Reservation) => perform(`${r.name}様 チェックイン（${r.room}号室）`, () => checkIn(r.no));
  const doCheckOut = (r: Reservation) => perform(`${r.name}様 チェックアウト。${r.room}号室を清掃待ちにしました`, () => checkOut(r.no));

  return (
    <div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_19rem]">
      <div class="min-w-0 space-y-4">
        <div class="flex items-end justify-between">
          <div>
            <h1 class="text-xl font-bold">今日の受付</h1>
            <p class="mt-1 text-sm text-stone-500">
              到着 {arrivedToday()}/{arrivedToday() + arrivals().length}・出発 {departedToday()}/{departedToday() + departures().length}・今夜の空室 {Math.max(sellable(), 0)}
            </p>
          </div>
          <Segmented label="一覧" options={tabs} value={tab()} onChange={setTab}
            counts={{ 到着: arrivals().length, 出発: departures().length, 滞在中: staying().length }} />
        </div>

        <section class="panel divide-y divide-stone-100 overflow-hidden">
          <Show when={tab() === "到着"}>
            <For each={arrivals()} fallback={<Empty>本日の到着はすべて受付済みです</Empty>}>
              {(r) => {
                const rm = () => room(r.room);
                const blocker = () => checkInBlocker(r);
                return (
                  <Row r={r} lead={r.arrival || "時刻未定"} detail={<span>{nights(r.checkIn, r.checkOut)}泊・{guests(r)}・{r.roomType}</span>}
                    flags={<>
                      <Show when={rm()?.housekeeping === "清掃待ち"}><Flag tone="warn"><Icon name="broom" class="h-3 w-3" />清掃待ち</Flag></Show>
                      <Show when={balance(r) > 0}><Flag tone="info">未収 {yen(balance(r))}</Flag></Show>
                    </>}
                    action={<>
                      <button class="btn-primary w-full" disabled={!!blocker()} aria-describedby={blocker() ? `why-${r.no}` : undefined} onClick={() => doCheckIn(r)}>チェックイン</button>
                      <Show when={blocker()}><p id={`why-${r.no}`} class="mt-1 text-center text-[11px] leading-tight text-stone-500">{blocker()}</p></Show>
                    </>} />
                );
              }}
            </For>
          </Show>
          <Show when={tab() === "出発"}>
            <For each={departures()} fallback={<Empty>本日の出発はすべて完了しました</Empty>}>
              {(r) => (
                <Row r={r} lead={`${md(r.checkIn)}〜`} detail={<span>{nights(r.checkIn, r.checkOut)}泊・{guests(r)}</span>}
                  flags={<>
                    <Show when={r.checkOut < TODAY}><Flag tone="warn">{md(r.checkOut)}出発予定を過ぎています</Flag></Show>
                    <Show when={balance(r) > 0} fallback={<Flag tone="info">精算済</Flag>}><Flag tone="warn">未収 {yen(balance(r))}</Flag></Show>
                  </>}
                  action={<Show when={balance(r) > 0} fallback={<button class="btn-primary w-full" onClick={() => doCheckOut(r)}>チェックアウト</button>}>
                    <button class="btn w-full" onClick={() => openReservation(r.no, "会計")}><Icon name="yen" />精算へ</button>
                  </Show>} />
              )}
            </For>
          </Show>
          <Show when={tab() === "滞在中"}>
            <For each={staying()} fallback={<Empty>滞在中のお客様はいません</Empty>}>
              {(r) => <Row r={r} lead={`〜${md(r.checkOut)}`} detail={<span>残り{nights(TODAY, r.checkOut)}泊・{guests(r)}</span>}
                flags={<Show when={balance(r) > 0}><Flag tone="info">未収 {yen(balance(r))}</Flag></Show>} />}
            </For>
          </Show>
        </section>
      </div>

      <aside class="grid content-start gap-4 lg:grid-cols-2 xl:grid-cols-1">
        <section class="panel">
          <h2 class="flex items-center justify-between px-4 pt-3 pb-2 text-sm font-semibold">確認待ちの取込<span class="text-stone-500">{inbox.items.length}</span></h2>
          <For each={inbox.items} fallback={<p class="px-4 pb-4 text-sm text-stone-500">ありません</p>}>
            {(i) => (
              <a href={`#/intake/${i.id}`} class="flex items-start gap-3 border-t border-stone-100 px-4 py-2.5 hover:bg-stone-50">
                <Icon name={i.kind === "口述" ? "mic" : "mail"} class="mt-0.5 h-4 w-4 shrink-0 text-stone-500" />
                <span class="min-w-0 text-sm">
                  <span class="block truncate">{i.summary}</span>
                  <span class="text-xs text-stone-500">{i.kind}・{i.received}・{i.match ? "既存予約" : "新規"}</span>
                </span>
              </a>
            )}
          </For>
        </section>

        <section class="panel">
          <h2 class="flex items-center justify-between px-4 pt-3 pb-2 text-sm font-semibold">清掃待ち<span class="text-stone-500">{dirty().length}</span></h2>
          <For each={dirty()} fallback={<p class="px-4 pb-4 text-sm text-stone-500">すべて清掃済みです</p>}>
            {(rm) => {
              const next = () => arrivals().find((r) => r.room === rm.no);
              return (
                <div class="flex items-center gap-3 border-t border-stone-100 px-4 py-2.5 text-sm">
                  <span class="font-semibold tabular-nums">{rm.no}</span>
                  <span class="min-w-0 flex-1 truncate text-xs text-stone-500">{next() ? `${next()!.arrival || ""} ${next()!.name}様が到着予定` : rm.type}</span>
                  <button class="btn py-1" onClick={() => perform(`${rm.no}号室を清掃済みにしました`, () => markCleaned(rm.no))}><Icon name="check" />完了</button>
                </div>
              );
            }}
          </For>
        </section>
      </aside>
    </div>
  );
}
