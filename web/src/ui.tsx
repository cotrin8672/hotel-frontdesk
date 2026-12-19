import { createSignal, For, Show, type JSX } from "solid-js";
import type { Reservation, State, Undo, YesNo } from "./data";

// Reservation shown in the side panel; shared so every screen can open it.
export const [openNo, setOpenNo] = createSignal<string>();
export const [panelTab, setPanelTab] = createSignal<"概要" | "会計" | "履歴">("概要");
export const openReservation = (no: string, tab: "概要" | "会計" | "履歴" = "概要") => {
  setPanelTab(tab);
  setOpenNo(no);
};
export const go = (path: string) => (location.hash = `#/${path}`);

type Toast = { id: number; text: string; undo?: Undo };
// One toast at a time: only the latest action can be undone, so older undo buttons never linger.
const [toast, setToast] = createSignal<Toast>();
let toastId = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
const startTimer = (id: number) => {
  clearTimeout(timer);
  timer = setTimeout(() => setToast((t) => (t?.id === id ? undefined : t)), 7000);
};
/** Shows a short confirmation; state changes pass their undo so a slip costs one click, not a confirm dialog. */
export function notify(text: string, undo?: Undo) {
  const id = ++toastId;
  setToast({ id, text, undo });
  startTimer(id);
}

let lastActionAt = 0;
/**
 * Runs a state change from a button and confirms it with an undoable toast.
 * Clicks within 700ms of the previous action are ignored so a double click cannot hit the button that replaced the first one.
 */
export function perform(text: string, change: () => Undo | undefined, refused?: string) {
  if (Date.now() - lastActionAt < 700) return;
  lastActionAt = Date.now();
  const undo = change();
  if (undo) notify(text, undo);
  else if (refused) notify(refused);
}

export function Toasts() {
  return (
    <div class="pointer-events-none fixed bottom-5 left-1/2 z-50 -translate-x-1/2">
      <Show when={toast()} keyed>
        {(t) => (
          <div class="pointer-events-auto flex items-center gap-4 rounded-xl bg-stone-900 py-2.5 pr-2.5 pl-4 text-sm text-white shadow-lg"
            onMouseEnter={() => clearTimeout(timer)} onMouseLeave={() => startTimer(t.id)}
            onFocusIn={() => clearTimeout(timer)} onFocusOut={() => startTimer(t.id)}>
            <span role="status" aria-live="polite">{t.text}</span>
            <Show when={t.undo}>
              <button class="rounded-lg px-2 py-1 font-medium text-teal-300 hover:bg-white/10"
                onClick={() => notify(t.undo!() ? "元に戻しました" : "後から別の操作があったため、元に戻せませんでした")}>元に戻す</button>
            </Show>
            <button class="rounded-lg p-1 text-stone-500 hover:bg-white/10 hover:text-white" aria-label="閉じる" onClick={() => setToast(undefined)}>
              <Icon name="x" class="h-3.5 w-3.5" />
            </button>
          </div>
        )}
      </Show>
    </div>
  );
}

const stateStyle: Record<State, string> = {
  下書き: "bg-stone-100 text-stone-600",
  確定: "bg-sky-50 text-sky-700",
  宿泊中: "bg-teal-50 text-teal-700",
  宿泊完了: "bg-stone-100 text-stone-500",
  取消: "bg-rose-50 text-rose-600",
};
export const StateBadge = (p: { state: State }) => (
  <span class={`inline-flex shrink-0 items-center rounded-md px-1.5 py-0.5 text-xs font-medium ${stateStyle[p.state]}`}>{p.state}</span>
);

const chip = (label: string, full: string, v: YesNo) =>
  v !== "NO" && (
    <span
      title={`${full}：${v === "YES" ? "あり" : "未確認"}`}
      class="inline-flex h-5 items-center rounded px-1.5 text-[11px] whitespace-nowrap"
      classList={{ "bg-stone-800 text-white": v === "YES", "border border-dashed border-amber-500 text-amber-700": v === "UNKNOWN" }}
    >
      {label}{v === "UNKNOWN" ? "?" : ""}
    </span>
  );
/** Only what needs attention is shown: requested services filled, unknown ones dashed with "?", declined ones hidden. */
export const Services = (p: { r: Pick<Reservation, "parking" | "breakfast" | "dinner"> }) => (
  <span class="inline-flex shrink-0 gap-1">{chip("駐車", "駐車場", p.r.parking)}{chip("朝食", "朝食", p.r.breakfast)}{chip("夕食", "夕食", p.r.dinner)}</span>
);

const paths: Record<string, string> = {
  today: "M4 5h16v15H4zM4 10h16M9 3v4M15 3v4",
  list: "M4 6h16M4 12h16M4 18h10",
  rooms: "M3 21V7l9-4 9 4v14M9 21v-6h6v6",
  inbox: "M4 13l2-8h12l2 8M4 13v6h16v-6M4 13h5l1 2h4l1-2h5",
  plus: "M12 5v14M5 12h14",
  search: "M11 19a8 8 0 1 1 5.3-2L21 21",
  x: "M6 6l12 12M18 6L6 18",
  check: "M5 12l5 5L20 7",
  mic: "M12 15a3 3 0 0 0 3-3V6a3 3 0 0 0-6 0v6a3 3 0 0 0 3 3zM5 11a7 7 0 0 0 14 0M12 18v3",
  mail: "M3 6h18v12H3zM3 7l9 6 9-6",
  file: "M6 3h9l5 5v13H6zM14 3v6h6",
  alert: "M12 9v4M12 17h.01M10.3 3.9L2 18a2 2 0 0 0 1.7 3h16.6a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z",
  broom: "M14 4l6 6M4 20l7-7M9 11l4 4-3 5H4v-6z",
  yen: "M6 4l6 8 6-8M12 12v8M8 13h8M8 16h8",
  door: "M5 21V4h10v17M15 12h.01M15 4l4 2v15",
  arrow: "M5 12h14M13 6l6 6-6 6",
};
export const Icon = (p: { name: keyof typeof paths; class?: string }) => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" class={p.class ?? "h-4 w-4"} aria-hidden="true">
    <path d={paths[p.name]} />
  </svg>
);

export function Segmented<T extends string>(p: { options: readonly T[]; value: T; onChange: (v: T) => void; label: string; counts?: Partial<Record<T, number>> }) {
  return (
    <div class="inline-flex rounded-lg bg-stone-200/60 p-0.5" role="radiogroup" aria-label={p.label}>
      <For each={p.options}>
        {(o) => (
          <button
            role="radio"
            aria-checked={p.value === o}
            class="flex items-center gap-1.5 rounded-md px-3 py-1 text-sm"
            classList={{ "bg-white font-medium text-stone-900 shadow-sm": p.value === o, "text-stone-500 hover:text-stone-800": p.value !== o }}
            onClick={() => p.onChange(o)}
          >
            {o}
            <Show when={p.counts?.[o] !== undefined}><span class="text-xs text-stone-500 tabular-nums">{p.counts![o]}</span></Show>
          </button>
        )}
      </For>
    </div>
  );
}

export const Kbd = (p: { children: JSX.Element }) => (
  <kbd class="rounded border border-stone-300 bg-white px-1 font-sans text-[10px] text-stone-500">{p.children}</kbd>
);

export const Empty = (p: { children: JSX.Element }) => <p class="px-4 py-10 text-center text-sm text-stone-500">{p.children}</p>;
