import { createSignal, For, Show } from "solid-js";
import { find, inbox, md, resolveIntake, saveReservation, yesNo, type Candidate, type Intake as IntakeT, type YesNo } from "../data";
import { BookingForm } from "./Booking";
import { go, Icon, notify, openReservation } from "../ui";

const labels: Record<Candidate["key"], string> = {
  name: "氏名", kana: "フリガナ", phone: "電話", checkIn: "到着日", checkOut: "出発日", adults: "大人", roomType: "部屋タイプ",
  arrival: "到着予定", parking: "駐車場", breakfast: "朝食", dinner: "夕食", notes: "備考",
};
const show = (k: Candidate["key"], v: string) => (["parking", "breakfast", "dinner"].includes(k) ? yesNo(v as YesNo) : v || "—");

/** Original text with the evidence of each candidate highlighted. */
function Source(p: { intake: IntakeT }) {
  const parts = () => {
    const ev = p.intake.candidates.map((c) => c.evidence.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
    return ev.length ? p.intake.body.split(new RegExp(`(${ev.join("|")})`)) : [p.intake.body];
  };
  const isEvidence = (s: string) => p.intake.candidates.some((c) => c.evidence === s);
  return (
    <div>
      <p class="mb-2 flex items-center gap-2 text-xs text-stone-500">
        <Icon name={p.intake.kind === "口述" ? "mic" : "mail"} />{p.intake.kind}・{p.intake.received}・{p.intake.from}
      </p>
      <p class="text-sm leading-7 whitespace-pre-wrap">
        <For each={parts()}>{(s) => <span classList={{ "rounded bg-amber-100 px-0.5": isEvidence(s) }}>{s}</span>}</For>
      </p>
      <ul class="mt-3 space-y-1 border-t border-stone-100 pt-3 text-xs text-stone-500">
        <For each={p.intake.warnings}>{(w) => <li class="flex gap-1.5"><Icon name="alert" class="mt-0.5 h-3 w-3 shrink-0 text-amber-600" />{w}</li>}</For>
      </ul>
    </div>
  );
}

/** Changes to an existing reservation: show only the differences and apply the checked ones. */
function ChangeReview(p: { intake: IntakeT }) {
  const r = find(p.intake.match!)!;
  const rows = p.intake.candidates.map((c) => ({ ...c, current: String(r[c.key] ?? ""), next: c.key === "notes" && r.notes ? `${r.notes}\n${c.value}` : c.value }));
  const [picked, setPicked] = createSignal(new Set<string>());
  const toggle = (k: string) => setPicked((s) => { const n = new Set(s); n.has(k) ? n.delete(k) : n.add(k); return n; });

  const apply = () => {
    const chosen = rows.filter((x) => picked().has(x.key));
    const diff = chosen.map((x) => `${labels[x.key]}：${show(x.key, x.current)} → ${x.key === "notes" ? `＋${x.value}` : show(x.key, x.value)}`).join("、");
    saveReservation({ ...r, ...Object.fromEntries(chosen.map((x) => [x.key, x.next])) }, `${p.intake.kind}の取込（${p.intake.id}）から反映：${diff}`);
    resolveIntake(p.intake.id);
    notify(`${r.name}様の予約に ${picked().size} 項目を反映しました`);
    openReservation(r.no, "履歴");
    go("intake");
  };

  return (
    <div class="space-y-4">
      <div>
        <h1 class="text-xl font-bold">{r.name}様の予約の変更</h1>
        <button class="mt-0.5 text-xs text-stone-500 underline-offset-2 hover:underline" onClick={() => openReservation(r.no)}>{r.no}・{md(r.checkIn)}から{r.room ? `・${r.room}号室` : ""}（予約を開く）</button>
      </div>
      <div class="panel overflow-hidden">
        <table class="w-full text-sm">
          <thead class="border-b border-stone-200 text-left text-xs text-stone-500">
            <tr><th class="w-10 py-2 pl-4" /><th class="py-2">項目</th><th>現在</th><th /><th>変更後</th></tr>
          </thead>
          <tbody>
            <For each={rows}>
              {(x) => (
                <tr class="cursor-pointer border-b border-stone-100 last:border-0 hover:bg-stone-50" onClick={() => toggle(x.key)}>
                  <td class="py-3 pl-4"><input type="checkbox" class="h-4 w-4 accent-teal-700" checked={picked().has(x.key)} aria-label={`${labels[x.key]}を反映`} onClick={(e) => e.stopPropagation()} onChange={() => toggle(x.key)} /></td>
                  <td class="py-3 font-medium">{labels[x.key]}</td>
                  <td class="py-3 whitespace-pre-wrap text-stone-500" classList={{ "line-through decoration-stone-300": picked().has(x.key) && x.key !== "notes" }}>{show(x.key, x.current)}</td>
                  <td class="text-stone-400"><Icon name="arrow" /></td>
                  <td class="py-3 pr-4">
                    <span class="font-medium whitespace-pre-wrap" classList={{ "text-teal-800": picked().has(x.key) }}>{x.key === "notes" ? `＋ ${x.value}` : show(x.key, x.value)}</span>
                    <span class="block text-xs text-stone-500">「{x.evidence}」</span>
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </div>
      <p class="text-xs text-stone-500">ここに無い項目（駐車場・朝食など）は変更されません。備考は既存の内容の後ろに追記します。</p>
      <div class="flex items-center gap-2">
        <button class="btn-primary" disabled={!picked().size} onClick={apply}>選択した {picked().size} 件を反映</button>
        <button class="btn" onClick={() => setPicked(new Set(rows.map((x) => x.key)))}>すべて選択</button>
        <button class="btn-ghost ml-auto" onClick={() => { notify("この取込を反映せずに完了にしました", resolveIntake(p.intake.id)); go("intake"); }}>反映せずに完了</button>
      </div>
    </div>
  );
}

export default function Intake(p: { id: string }) {
  // Without an id the inbox opens the oldest item; an id that is no longer queued never falls back to another guest's intake.
  const current = () => (p.id ? inbox.items.find((i) => i.id === p.id) : inbox.items[0]);

  return (
    <div class="space-y-5">
      <nav class="flex flex-wrap items-center gap-2" aria-label="確認待ちの取込">
        <span class="mr-2 text-sm font-medium text-stone-500">確認待ち {inbox.items.length}</span>
        <For each={inbox.items}>
          {(i) => (
            <a href={`#/intake/${i.id}`} aria-current={current() === i ? "page" : undefined}
              class="flex items-center gap-2 rounded-lg border px-3 py-1.5 text-sm"
              classList={{ "border-stone-900 bg-stone-900 text-white": current() === i, "border-stone-200 bg-white hover:border-stone-400": current() !== i }}>
              <Icon name={i.kind === "口述" ? "mic" : "mail"} class="h-3.5 w-3.5 opacity-70" />{i.summary}
              <span class="text-xs opacity-60">{i.received}</span>
            </a>
          )}
        </For>
      </nav>

      <Show when={current()} keyed fallback={
        <div class="flex h-64 flex-col items-center justify-center gap-3 rounded-xl border border-dashed border-stone-300 text-sm text-stone-500">
          {p.id ? `取込 ${p.id} は処理済みです` : "確認待ちの取込はありません"}
          <a class="btn" href={inbox.items.length ? "#/intake" : "#/today"}>{inbox.items.length ? "次の取込を確認する" : "今日の受付へ"}</a>
        </div>
      }>
        {(i) => (
          <Show when={i.match} fallback={
            <BookingForm title="取込から新規予約" source={i.kind} intro={{ kind: i.kind === "口述" ? "voice" : "mail", text: i.body }}
              onSaved={() => { resolveIntake(i.id); go("intake"); }} />
          }>
            <div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
              <ChangeReview intake={i} />
              <div class="panel h-fit p-4"><Source intake={i} /></div>
            </div>
          </Show>
        )}
      </Show>
    </div>
  );
}
