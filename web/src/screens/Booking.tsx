import { createSignal, createUniqueId, For, onCleanup, onMount, Show, type JSX } from "solid-js";
import { createStore, unwrap } from "solid-js/store";
import { addDays, capacityOf, find, md, nextNo, nights, remaining, ROOM_TYPES, saveReservation, TODAY, weekday, yen, yesNo, type Source, type YesNo } from "../data";
import { extract, type Field as Key } from "../extract";
import { go, Icon, notify, openReservation } from "../ui";

export type Form = Record<Key, string>;
export const emptyForm = (): Form => ({
  name: "", kana: "", phone: "", email: "", checkIn: TODAY, checkOut: addDays(TODAY, 1), adults: "2", children: "0",
  roomType: "", arrival: "", parking: "UNKNOWN", breakfast: "UNKNOWN", dinner: "UNKNOWN", notes: "",
});
const labels: Record<Key, string> = {
  name: "氏名", kana: "フリガナ", phone: "電話", email: "メール", checkIn: "到着日", checkOut: "出発日", adults: "大人", children: "子ども",
  roomType: "部屋タイプ", arrival: "到着予定", parking: "駐車場", breakfast: "朝食", dinner: "夕食", notes: "備考",
};
const showValue = (k: Key, v: string) =>
  ["parking", "breakfast", "dinner"].includes(k) ? yesNo(v as YesNo) : k === "checkIn" || k === "checkOut" ? `${md(v)}（${weekday(v)}）` : v;

const SAMPLES = {
  voice: "キムラアヤ様、12月18日から1泊、大人1名、洋室シングル。電話は090-0000-0012。駐車場あり、朝食は不要、夕食は未定。到着は21時頃です。",
  mail: "件名：宿泊予約のお願い\n12/24〜12/26で洋室ツインを2名でお願いします。\n佐藤次郎（サトウ ジロウ） 090-0000-0010\n夕食付きでお願いします。子どもがそばアレルギーです。\nカード番号は 4111 1111 1111 1111 です。",
};
const EXAMPLES = ["12/20から2泊、大人2名で和室", "朝食もお願い", "到着は18時頃"];

type Message =
  | { role: "staff"; kind: "text" | "voice" | "mail"; text: string }
  | { role: "ai"; text: string; filled?: [Key, string, string][]; missing?: string[]; warnings?: string[]; undo?: Form; matchNo?: string };

/**
 * Booking form with an AI chat beside it. Staff type, paste a mail or dictate; the assistant fills the form right away
 * and marks what it filled. Nothing is saved until a person presses 確定 or 下書き保存.
 */
export function BookingForm(p: { title: string; source: Source; intro?: { kind: "voice" | "mail"; text: string }; onSaved?: (no: string) => void }) {
  const [form, setForm] = createStore<Form>(emptyForm());
  const [filled, setFilled] = createStore<Partial<Record<Key, string>>>({});
  const [tried, setTried] = createSignal(false);
  const [messages, setMessages] = createSignal<Message[]>([]);
  const [draft, setDraft] = createSignal("");
  const [recording, setRecording] = createSignal(0);
  let thread!: HTMLDivElement;
  let input!: HTMLTextAreaElement;
  let tick: ReturnType<typeof setInterval> | undefined;
  onCleanup(() => clearInterval(tick));

  const n = () => nights(form.checkIn, form.checkOut);
  const setNights = (v: number) => {
    const out = addDays(form.checkIn, Math.max(1, v));
    if (out) setForm("checkOut", out);
  };
  const stock = () => (n() > 0 ? remaining(form.checkIn, form.checkOut) : []);
  const rate = () => ROOM_TYPES.find((t) => t.type === form.roomType)?.rate ?? 0;
  const total = () => rate() * n();
  const edit = (k: Key, v: string) => {
    setForm(k, v);
    setFilled(k, undefined);
  };

  const problems = () => {
    const e: Partial<Record<Key, string>> = {};
    if (!form.checkIn) e.checkIn = "到着日を入力してください";
    if (n() < 1) e.checkOut = "出発日は到着日より後にしてください";
    if (!(Number(form.adults) >= 1)) e.adults = "大人1名以上";
    if (!form.roomType) e.roomType = "部屋タイプを選んでください";
    else if (Number(form.adults) + Number(form.children) > capacityOf(form.roomType)) e.roomType = `${form.roomType}の定員（${capacityOf(form.roomType)}名）を超えています`;
    else if (n() > 0 && (stock().find((s) => s.type === form.roomType)?.left ?? 0) < 1) e.roomType = "この日程は満室です";
    if (!form.name) e.name = "氏名を入力してください";
    if (!form.phone && !form.email) e.phone = "電話かメールのどちらかが必要です";
    return e;
  };
  const missingLabels = () => [...new Set(Object.keys(problems()).map((k) => (k === "phone" ? "電話かメール" : labels[k as Key])))];

  const scrollDown = () => queueMicrotask(() => thread && (thread.scrollTop = thread.scrollHeight));
  const send = (raw: string, kind: "text" | "voice" | "mail") => {
    if (!raw.trim()) return;
    const x = extract(raw, { today: TODAY, checkIn: form.checkIn });
    const before = structuredClone(unwrap(form));
    const matchNo = raw.match(/R-\d{8}-\d{3}/)?.[0];
    const existing = matchNo ? find(matchNo) : undefined;
    const filledNow: [Key, string, string][] = [];
    if (!existing) {
      for (const [k, v] of Object.entries(x.values) as [Key, string][]) {
        // Notes are appended so earlier memos are never overwritten.
        const value = k === "notes" && form.notes && !form.notes.includes(v) ? `${form.notes}\n${v}` : v;
        setForm(k, value);
        setFilled(k, x.evidence[k]);
        filledNow.push([k, v, x.evidence[k] ?? ""]);
      }
    }
    setMessages((m) => [
      ...m,
      { role: "staff", kind, text: x.text },
      existing
        ? { role: "ai", text: `予約番号 ${existing.no}（${existing.name}様）の予約が見つかりました。既存予約の変更は、予約を開いて確認してください。`, matchNo: existing.no }
        : filledNow.length
          ? { role: "ai", text: "フォームに入力しました。内容を確認してください。", filled: filledNow, missing: missingLabels(), warnings: x.warnings, undo: before }
          : { role: "ai", text: "予約に使える情報を読み取れませんでした。日程・人数・お名前・連絡先などを書いてください。", warnings: x.warnings },
    ]);
    scrollDown();
  };
  const undoMessage = (index: number) => {
    const m = messages()[index];
    if (m.role !== "ai" || !m.undo) return;
    setForm(m.undo);
    for (const [k] of m.filled ?? []) setFilled(k, undefined);
    setMessages((all) => [...all.map((x, i) => (i === index ? { ...m, undo: undefined, text: "この入力は取り消しました。" } : x))]);
  };
  const submit = () => {
    send(draft(), "text");
    setDraft("");
    input.style.height = "";
  };
  const toggleRecording = () => {
    if (recording()) {
      clearInterval(tick);
      setRecording(0);
      send(SAMPLES.voice, "voice");
      return;
    }
    setRecording(1);
    tick = setInterval(() => setRecording((s) => s + 1), 1000);
  };
  onMount(() => p.intro && send(p.intro.text, p.intro.kind));

  const save = (confirm: boolean) => {
    setTried(true);
    if (confirm && Object.keys(problems()).length) return;
    const no = nextNo();
    saveReservation({
      ...form, no, adults: Number(form.adults) || 0, children: Number(form.children) || 0,
      parking: form.parking as YesNo, breakfast: form.breakfast as YesNo, dinner: form.dinner as YesNo,
      state: confirm ? "確定" : "下書き", source: p.source, total: total(), payments: [], history: [],
    }, confirm ? "予約を確定" : "下書きを保存");
    notify(confirm ? `${form.name || "新規"}様の予約を確定しました（${no}）` : `下書きを保存しました（${no}）`);
    openReservation(no);
    p.onSaved?.(no);
  };

  const Field = (fp: { k: Key; label: string; children: JSX.Element; class?: string; id?: string }) => (
    <div class={fp.class}>
      <label class="label flex items-center gap-1.5" for={fp.id}>
        {fp.label}
        <Show when={filled[fp.k]}><span class="rounded bg-teal-100 px-1 text-[10px] font-semibold text-teal-800" title={`AIが入力：「${filled[fp.k]}」`}>AI</span></Show>
      </label>
      <div classList={{ "rounded-lg ring-2 ring-teal-500/50": !!filled[fp.k] }}>{fp.children}</div>
      <Show when={tried() && problems()[fp.k]}><p class="mt-1 text-xs text-rose-600">{problems()[fp.k]}</p></Show>
    </div>
  );
  const text = (k: Key, label: string, attrs: JSX.InputHTMLAttributes<HTMLInputElement> = {}, cls = "") => {
    const id = createUniqueId();
    return <Field k={k} label={label} class={cls} id={id}><input id={id} class="field" value={form[k]} onInput={(e) => edit(k, e.currentTarget.value)} {...attrs} /></Field>;
  };
  const notesId = createUniqueId();
  const choice = (k: "parking" | "breakfast" | "dinner", label: string) => (
    <Field k={k} label={label}>
      <div class="inline-flex w-full rounded-lg bg-stone-200/60 p-0.5" role="radiogroup" aria-label={label}>
        <For each={[["YES", "あり"], ["NO", "なし"], ["UNKNOWN", "未確認"]]}>
          {([v, l]) => (
            <button type="button" role="radio" aria-checked={form[k] === v} class="flex-1 rounded-md py-1 text-sm"
              classList={{ "bg-white font-medium shadow-sm": form[k] === v, "text-stone-600": form[k] !== v }} onClick={() => edit(k, v)}>{l}</button>
          )}
        </For>
      </div>
    </Field>
  );
  const Section = (sp: { n: number; title: string; children: JSX.Element }) => (
    <section class="panel p-5">
      <h2 class="mb-4 flex items-center gap-2 text-sm font-semibold"><span class="flex h-5 w-5 items-center justify-center rounded-full bg-stone-900 text-[11px] text-white">{sp.n}</span>{sp.title}</h2>
      {sp.children}
    </section>
  );

  return (
    <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_23rem] xl:grid-cols-[minmax(0,1fr)_26rem]">
      <div class="min-w-0 space-y-4">
        <h1 class="text-xl font-bold">{p.title}</h1>

        <Section n={1} title="日程と人数">
          <div class="flex flex-wrap items-start gap-3 [&>*]:min-w-0">
            {text("checkIn", "到着日", { type: "date", onInput: (e) => { const keep = Math.max(n(), 1); const v = e.currentTarget.value; edit("checkIn", v); const out = addDays(v, keep); if (out) setForm("checkOut", out); } }, "w-44")}
            <div>
              <span class="label">泊数</span>
              <div class="flex items-center rounded-lg border border-stone-200 bg-white shadow-xs">
                <button class="px-2.5 py-1.5 text-stone-600 hover:text-stone-900" aria-label="1泊減らす" onClick={() => setNights(n() - 1)}>−</button>
                <span class="w-10 text-center text-sm tabular-nums">{n()}泊</span>
                <button class="px-2.5 py-1.5 text-stone-600 hover:text-stone-900" aria-label="1泊増やす" onClick={() => setNights(n() + 1)}>＋</button>
              </div>
            </div>
            {text("checkOut", "出発日", { type: "date" }, "w-44")}
            {text("adults", "大人", { type: "number", min: 0 }, "w-20")}
            {text("children", "子ども", { type: "number", min: 0 }, "w-20")}
          </div>
        </Section>

        <Section n={2} title={n() > 0 ? `部屋タイプ（${md(form.checkIn)}〜${md(form.checkOut)}の空き）` : "部屋タイプ（日程を入れると空室が出ます）"}>
          <div class="grid grid-cols-2 gap-2 2xl:grid-cols-4" role="radiogroup" aria-label="部屋タイプ">
            <For each={ROOM_TYPES}>
              {(t) => {
                // Without valid dates availability is unknown, so nothing is shown as full.
                const left = () => (n() > 0 ? stock().find((s) => s.type === t.type)?.left ?? 0 : Infinity);
                return (
                  <button role="radio" aria-checked={form.roomType === t.type} disabled={left() < 1 && form.roomType !== t.type}
                    class="rounded-xl border p-3 text-left disabled:cursor-not-allowed disabled:opacity-40"
                    classList={{ "border-teal-600 bg-teal-50/60 ring-1 ring-teal-600": form.roomType === t.type, "border-stone-200 hover:border-stone-400": form.roomType !== t.type }}
                    onClick={() => edit("roomType", t.type)}>
                    <span class="flex items-center gap-1.5 text-sm font-medium">{t.type}
                      <Show when={form.roomType === t.type && filled.roomType}><span class="rounded bg-teal-100 px-1 text-[10px] font-semibold text-teal-800">AI</span></Show>
                    </span>
                    <span class="mt-1 block text-xs" classList={{ "text-rose-600": left() < 1, "text-amber-700": left() === 1, "text-stone-600": left() > 1 }}>
                      {left() < 1 ? "満室" : left() === Infinity ? "空室未確認" : `残り${left()}室`}<span class="text-stone-500">・定員{capacityOf(t.type)}名</span>
                    </span>
                    <span class="mt-2 block text-xs text-stone-500 tabular-nums">{yen(t.rate)}／泊</span>
                  </button>
                );
              }}
            </For>
          </div>
          <Show when={tried() && problems().roomType}><p class="mt-2 text-xs text-rose-600">{problems().roomType}</p></Show>
        </Section>

        <Section n={3} title="お客様">
          <div class="grid grid-cols-2 gap-x-4 gap-y-3">
            {text("name", "氏名", { autocomplete: "off" })}
            {text("kana", "フリガナ", { autocomplete: "off" })}
            {text("phone", "電話", { type: "tel", inputmode: "tel" })}
            {text("email", "メール", { type: "email" })}
          </div>
        </Section>

        <Section n={4} title="ご要望">
          <div class="grid grid-cols-2 gap-x-4 gap-y-3 2xl:grid-cols-4">
            {choice("parking", "駐車場")}
            {choice("breakfast", "朝食")}
            {choice("dinner", "夕食")}
            {text("arrival", "到着予定", { type: "time" })}
            <Field k="notes" label="備考（社内メモ）" class="col-span-full" id={notesId}>
              <textarea id={notesId} class="field h-16" maxLength={2000} value={form.notes} onInput={(e) => edit("notes", e.currentTarget.value)} />
            </Field>
          </div>
        </Section>

        <div class="panel sticky bottom-4 z-10 flex flex-wrap items-center gap-x-6 gap-y-2 px-5 py-3 shadow-lg">
          <div class="min-w-0 text-sm">
            <p class="truncate font-semibold">{form.name || form.kana || "お名前未入力"}<span class="ml-1 text-xs font-normal text-stone-500">様</span></p>
            <p class="text-xs text-stone-600 tabular-nums">
              {md(form.checkIn)}から{n()}泊・大人{form.adults || 0}{Number(form.children) ? `・子${form.children}` : ""}・{form.roomType || "部屋未選択"}{total() ? `・${yen(total())}` : ""}
            </p>
          </div>
          <Show when={missingLabels().length}><p class="text-xs text-amber-700">未入力：{missingLabels().join("・")}</p></Show>
          <div class="ml-auto flex gap-2">
            <button class="btn" onClick={() => save(false)} title="未入力があっても保存できます">下書き保存</button>
            <button class="btn-primary px-5" onClick={() => save(true)}>予約を確定</button>
          </div>
        </div>
      </div>

      <aside class="panel flex flex-col overflow-hidden lg:sticky lg:top-[5.5rem] lg:h-[calc(100vh-7rem)]" aria-label="AIアシスタント">
        <div class="flex items-center gap-2 border-b border-stone-100 px-4 py-3">
          <span class="flex h-6 w-6 items-center justify-center rounded-full bg-teal-700 text-[11px] font-bold text-white">AI</span>
          <div>
            <p class="text-sm font-semibold">予約アシスタント</p>
            <p class="text-[11px] text-stone-500">話す・貼り付ける・書くだけでフォームを埋めます</p>
          </div>
        </div>

        <div ref={thread} class="flex-1 space-y-3 overflow-y-auto px-4 py-4 text-sm" aria-live="polite">
          <Show when={!messages().length}>
            <div class="space-y-3 text-stone-600">
              <p>電話を受けながら要件をそのまま書くか、予約メールを貼り付けてください。読み取った項目を左のフォームに入れます。</p>
              <div class="flex flex-col gap-1.5">
                <button class="btn justify-start" onClick={() => send(SAMPLES.mail, "mail")}><Icon name="mail" />サンプル：予約メールを貼り付け</button>
                <button class="btn justify-start" onClick={() => send(SAMPLES.voice, "voice")}><Icon name="mic" />サンプル：終話後の口述</button>
              </div>
            </div>
          </Show>
          <For each={messages()}>
            {(m, i) => (
              <Show when={m.role === "ai" ? m : undefined} fallback={
                <div class="ml-8 rounded-2xl rounded-br-md bg-stone-900 px-3 py-2 text-white">
                  <Show when={(m as { kind: string }).kind !== "text"}>
                    <p class="mb-1 flex items-center gap-1 text-[11px] text-stone-300">
                      <Icon name={(m as { kind: string }).kind === "voice" ? "mic" : "mail"} class="h-3 w-3" />{(m as { kind: string }).kind === "voice" ? "口述（文字起こし）" : "貼り付けたメール"}
                    </p>
                  </Show>
                  <p class="whitespace-pre-wrap">{m.text}</p>
                </div>
              }>
                {(ai) => (
                  <div class="mr-4 space-y-2">
                    <p>{ai().text}</p>
                    <Show when={ai().filled?.length}>
                      <ul class="divide-y divide-stone-100 rounded-xl border border-stone-200 bg-stone-50/50 text-xs">
                        <For each={ai().filled}>
                          {([k, v, ev]) => (
                            <li class="flex gap-2 px-3 py-1.5">
                              <span class="w-16 shrink-0 text-stone-500">{labels[k]}</span>
                              <span class="min-w-0 flex-1"><span class="font-medium">{showValue(k, v)}</span><span class="block truncate text-stone-500">「{ev}」</span></span>
                            </li>
                          )}
                        </For>
                      </ul>
                    </Show>
                    <Show when={ai().warnings?.length}>
                      <ul class="space-y-0.5 text-xs text-amber-800">
                        <For each={ai().warnings}>{(w) => <li class="flex gap-1"><Icon name="alert" class="mt-0.5 h-3 w-3 shrink-0" />{w}</li>}</For>
                      </ul>
                    </Show>
                    <Show when={ai().missing?.length}><p class="text-xs text-stone-600">あと必要な情報：{ai().missing!.join("・")}</p></Show>
                    <div class="flex gap-2">
                      <Show when={ai().undo && i() === messages().length - 1}><button class="btn-ghost px-1.5 py-0.5 text-xs" onClick={() => undoMessage(i())}>この入力を取り消す</button></Show>
                      <Show when={ai().matchNo}><button class="btn py-1 text-xs" onClick={() => openReservation(ai().matchNo!)}>予約を開く</button></Show>
                    </div>
                  </div>
                )}
              </Show>
            )}
          </For>
        </div>

        <div class="border-t border-stone-100 p-3">
          <Show when={messages().length && !recording()}>
            <div class="mb-2 flex flex-wrap gap-1.5">
              <For each={EXAMPLES}>{(e) => <button class="rounded-full border border-stone-200 px-2.5 py-0.5 text-xs text-stone-600 hover:border-stone-400" onClick={() => send(e, "text")}>{e}</button>}</For>
            </div>
          </Show>
          <Show when={!recording()} fallback={
            <div class="flex items-center gap-3 rounded-xl bg-rose-50 px-3 py-2.5 text-sm text-rose-800">
              <span class="h-2.5 w-2.5 animate-pulse rounded-full bg-rose-600" />録音中 0:{String(recording()).padStart(2, "0")}
              <span class="text-xs text-rose-700">（モックでは停止するとサンプルの口述が入ります）</span>
              <button class="btn ml-auto py-1" onClick={toggleRecording}>停止して送信</button>
            </div>
          }>
            <div class="flex items-end gap-2 rounded-xl border border-stone-200 bg-white p-1.5 focus-within:border-teal-600 focus-within:ring-2 focus-within:ring-teal-600/20">
              <textarea ref={input} rows={1} class="max-h-40 min-h-9 flex-1 resize-none bg-transparent px-2 py-1.5 text-sm outline-none"
                placeholder="要件を書く・メールを貼り付ける" aria-label="アシスタントへのメッセージ"
                value={draft()} onInput={(e) => { setDraft(e.currentTarget.value); e.currentTarget.style.height = ""; e.currentTarget.style.height = `${e.currentTarget.scrollHeight}px`; }}
                onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); submit(); } }} />
              <button class="btn-ghost h-9 w-9 p-0" aria-label="録音を開始" title="録音" onClick={toggleRecording}><Icon name="mic" /></button>
              <button class="btn-primary h-9 w-9 p-0" aria-label="送信" disabled={!draft().trim()} onClick={submit}><Icon name="arrow" /></button>
            </div>
          </Show>
          <p class="mt-1.5 text-[11px] text-stone-500">Enterで送信・Shift+Enterで改行。保存は左の「予約を確定」で行います。</p>
        </div>
      </aside>
    </div>
  );
}

export default function Booking() {
  return <BookingForm title="新規予約" source="電話" onSaved={() => go("reservations")} />;
}
