import { createEffect, createSignal, createUniqueId, For, onCleanup, onMount, Show } from "solid-js";
import {
  addPayment, assignRoom, balance, cancelBlocker, cancelReservation, checkIn, checkInBlocker, checkOut, checkOutBlocker, confirmBlocker,
  confirmDraft, confirmPayment, find, free, issueReceipt, md, nights, paid, paymentBlocker, room, voidPayment, voidReceipt, weekday, yen, yesNo,
  type Payment, type Reservation,
} from "../data";
import { Icon, notify, openNo, panelTab, perform, setOpenNo, setPanelTab, StateBadge } from "../ui";

const designs = {
  クラシック: { frame: "border-[6px] border-double border-amber-700/60", title: "font-serif text-amber-900 tracking-[0.5em] text-center" },
  和モダン: { frame: "bg-[#faf6ee] border border-stone-300", title: "font-serif tracking-[0.6em] text-stone-900 text-center" },
  コンテンポラリー: { frame: "border-t-[10px] border-slate-800", title: "font-sans font-bold tracking-wider text-slate-900" },
} as const;
type Design = keyof typeof designs;

/** Small inline "reason + confirm" form used for every destructive correction. */
function ReasonForm(p: { label: string; placeholder: string; onSubmit: (reason: string) => void; onCancel: () => void }) {
  const [reason, setReason] = createSignal("");
  const id = createUniqueId();
  return (
    <form class="flex w-full items-center gap-2" onSubmit={(e) => { e.preventDefault(); if (reason().trim()) p.onSubmit(reason()); }}>
      <label for={id} class="sr-only">{p.label}の理由</label>
      <input id={id} class="field flex-1 py-1" placeholder={p.placeholder} value={reason()} onInput={(e) => setReason(e.currentTarget.value)} ref={(el) => queueMicrotask(() => el.focus())} />
      <button class="btn border-rose-200 py-1 text-rose-700 hover:bg-rose-50" disabled={!reason().trim()}>{p.label}</button>
      <button type="button" class="btn-ghost" onClick={p.onCancel}>やめる</button>
    </form>
  );
}

function ReceiptDialog(p: { r: Reservation; payment?: Payment; onClose: () => void }) {
  let dialog!: HTMLDialogElement;
  const [design, setDesign] = createSignal<Design>("クラシック");
  const [to, setTo] = createSignal("");
  const [touched, setTouched] = createSignal(false);
  const [correcting, setCorrecting] = createSignal(false);
  createEffect(() => {
    if (p.payment && !dialog.open) {
      setTo(p.payment.receiptTo ?? p.r.name);
      setTouched(false);
      setCorrecting(false);
      dialog.showModal();
    }
  });
  const issued = () => p.payment?.receiptNo;
  // Mock tax split: the whole amount is 10% taxable accommodation, tax-inclusive.
  const tax = () => Math.floor(((p.payment?.amount ?? 0) * 10) / 110);
  const issue = () => {
    const no = issueReceipt(p.r.no, p.payment!.id, to());
    if (no) notify(`領収書 ${no} を発行しました`);
  };
  const correct = (reason: string) => {
    const old = issued();
    if (voidReceipt(p.r.no, p.payment!.id, reason)) notify(`領収書 ${old} を失効しました。宛名を直して再発行してください`);
    setCorrecting(false);
  };

  return (
    <dialog ref={dialog} onClose={p.onClose} aria-labelledby="receipt-title" class="m-auto w-[50rem] max-w-[95vw] rounded-2xl bg-white p-0 shadow-2xl">
      <Show when={p.payment}>
        {(pay) => (
          <div class="grid grid-cols-[1fr_17rem]">
            <div class="bg-stone-100 p-6">
              <div class={`relative mx-auto aspect-[210/297] w-full max-w-[22rem] bg-white p-7 text-[10px] shadow-md ${designs[design()].frame}`}>
                <Show when={!issued()}>
                  <span class="pointer-events-none absolute inset-0 flex items-center justify-center text-5xl font-bold text-rose-500/15 -rotate-[25deg]">見本</span>
                </Show>
                <p class={`text-lg ${designs[design()].title}`}>領収書</p>
                <p class="mt-2 text-right text-stone-600">No. {issued() ?? "発行時に採番"}<br />2026年12月12日</p>
                <p class="mt-4 border-b border-stone-400 pb-0.5 text-xs">{to() || "　"} 様</p>
                <p class="mt-5 text-center text-xl font-bold tabular-nums">{yen(pay().amount)}<span class="text-xs font-normal">（税込）</span></p>
                <p class="mt-1 text-center text-stone-600">10%対象 {yen(pay().amount)}（うち消費税 {yen(tax())}）※見本の税計算</p>
                <p class="mt-4">但し 宿泊代として（{md(p.r.checkIn)}〜{md(p.r.checkOut)}）</p>
                <div class="absolute right-7 bottom-7 text-right leading-relaxed">
                  <p class="text-xs font-bold">ホテル架空館</p><p>架空株式会社</p><p class="text-stone-600">登録番号 T0000000000000</p>
                </div>
              </div>
            </div>
            <div class="flex flex-col gap-4 p-5">
              <div class="flex items-center">
                <h3 id="receipt-title" class="font-semibold">領収書</h3>
                <button class="btn-ghost ml-auto" onClick={() => dialog.close()} aria-label="閉じる"><Icon name="x" /></button>
              </div>
              <div>
                <label class="label" for="receipt-to">宛名</label>
                <input id="receipt-to" class="field" value={to()} disabled={!!issued()} onInput={(e) => { setTo(e.currentTarget.value); setTouched(true); }} />
                <Show when={touched() && !to().trim()}><p class="mt-1 text-xs text-rose-600">宛名は空欄にできません</p></Show>
              </div>
              <fieldset disabled={!!issued()}>
                <legend class="label">デザイン</legend>
                <div class="space-y-1">
                  <For each={Object.keys(designs) as Design[]}>
                    {(d) => (
                      <label class="flex items-center gap-2 rounded-lg border px-2.5 py-1.5 text-sm" classList={{ "border-teal-600 bg-teal-50/50": design() === d, "border-stone-200": design() !== d }}>
                        <input type="radio" name="design" class="accent-teal-700" checked={design() === d} onChange={() => setDesign(d)} />{d}
                      </label>
                    )}
                  </For>
                </div>
              </fieldset>
              <Show when={pay().voidedReceipts?.length}>
                <p class="text-xs text-stone-600">失効済み：{pay().voidedReceipts!.join("、")}</p>
              </Show>
              <div class="mt-auto space-y-2">
                <Show when={issued()} fallback={<button class="btn-primary w-full py-2" disabled={!to().trim()} onClick={issue}>発行して印刷</button>}>
                  <p class="rounded-lg bg-teal-50 px-3 py-2 text-xs text-teal-900">{issued()} として発行済みです。再印刷しても番号は変わりません。</p>
                  <button class="btn w-full" title="モックでは印刷しません">再印刷</button>
                  <Show when={correcting()} fallback={<button class="btn-ghost w-full text-xs" onClick={() => setCorrecting(true)}>宛名などを訂正する（この番号を失効）</button>}>
                    <ReasonForm label="失効" placeholder="訂正の理由" onSubmit={correct} onCancel={() => setCorrecting(false)} />
                  </Show>
                </Show>
              </div>
            </div>
          </div>
        )}
      </Show>
    </dialog>
  );
}

function Overview(p: { r: Reservation }) {
  const rooms = () => free(p.r.checkIn, p.r.checkOut, p.r.roomType, p.r.no);
  return (
    <section class="panel divide-y divide-stone-100 text-sm">
      <div class="flex items-center px-4 py-2.5">
        <span class="w-24 text-stone-600">部屋</span>
        <Show when={p.r.state === "確定"} fallback={<span>{p.r.room ?? (p.r.state === "下書き" ? "確定後に割り当てます" : "—")}（{p.r.roomType}）</span>}>
          <select class="field w-48 py-1" value={p.r.room ?? ""} aria-label="部屋を割当"
            onChange={(e) => { const no = e.currentTarget.value; if (no) perform(`${no}号室を割り当てました`, () => assignRoom(p.r.no, no)); }}>
            <option value="">{p.r.roomType}・未割当</option>
            <Show when={p.r.room}><option value={p.r.room}>{p.r.room}（現在）</option></Show>
            <For each={rooms().filter((rm) => rm.no !== p.r.room)}>{(rm) => <option value={rm.no}>{rm.no}{room(rm.no)?.housekeeping === "清掃待ち" ? "（清掃待ち）" : ""}</option>}</For>
          </select>
        </Show>
      </div>
      <For each={[
        ["電話", p.r.phone || "—"], ["メール", p.r.email || "—"], ["到着予定", p.r.arrival || "未定"],
        ["駐車場", yesNo(p.r.parking)], ["朝食", yesNo(p.r.breakfast)], ["夕食", yesNo(p.r.dinner)], ["受付経路", p.r.source],
      ]}>
        {([k, v]) => <div class="flex px-4 py-2.5"><span class="w-24 shrink-0 text-stone-600">{k}</span><span classList={{ "text-amber-700": v === "未確認" }}>{v}</span></div>}
      </For>
      <div class="px-4 py-2.5"><p class="text-stone-600">備考</p><p class="mt-1 whitespace-pre-wrap">{p.r.notes || "—"}</p></div>
    </section>
  );
}

function Billing(p: { r: Reservation; onReceipt: (id: string) => void }) {
  const [amount, setAmount] = createSignal("");
  const [method, setMethod] = createSignal("現金");
  const [voiding, setVoiding] = createSignal<string>();
  createEffect(() => { p.r.no; setAmount(""); setVoiding(undefined); });
  const problem = () => (amount() ? paymentBlocker(p.r, Number(amount())) : "");
  const add = () => {
    const v = Number(amount());
    if (paymentBlocker(p.r, v)) return;
    perform(`${yen(v)}の入金を記録しました`, () => addPayment(p.r.no, v, method()));
    setAmount("");
  };
  return (
    <div class="space-y-4">
      <section class="panel grid grid-cols-3 divide-x divide-stone-100 text-center">
        <div class="p-3"><p class="text-xs text-stone-600">宿泊料金</p><p class="mt-0.5 font-semibold tabular-nums">{yen(p.r.total)}</p></div>
        <div class="p-3"><p class="text-xs text-stone-600">入金確認済</p><p class="mt-0.5 font-semibold tabular-nums">{yen(paid(p.r))}</p></div>
        <div class="p-3">
          <p class="text-xs text-stone-600">{balance(p.r) < 0 ? "過入金" : "未収"}</p>
          <p class="mt-0.5 font-semibold tabular-nums" classList={{ "text-amber-700": balance(p.r) > 0, "text-rose-700": balance(p.r) < 0 }}>{yen(Math.abs(balance(p.r)))}</p>
        </div>
      </section>

      <section class="panel divide-y divide-stone-100 text-sm">
        <For each={p.r.payments} fallback={<p class="p-4 text-stone-500">入金はまだありません</p>}>
          {(pay) => (
            <div class="px-4 py-2.5">
              <div class="flex items-center gap-3" classList={{ "text-stone-500": pay.voided }}>
                <div class="flex-1">
                  <p class="font-medium tabular-nums" classList={{ "line-through": pay.voided }}>{yen(pay.amount)}<span class="ml-2 text-xs font-normal text-stone-500">{md(pay.date)}・{pay.method}</span></p>
                  <Show when={pay.receiptNo}><p class="text-xs text-stone-600">領収書 {pay.receiptNo}</p></Show>
                  <Show when={pay.voided}><p class="text-xs">取消済み</p></Show>
                </div>
                <Show when={!pay.voided}>
                  <Show when={pay.confirmed} fallback={
                    <button class="btn py-1" onClick={() => perform(`${yen(pay.amount)}を確認済みにしました`, () => confirmPayment(p.r.no, pay.id), "未収額を超えるため確認できません")}>入金を確認</button>
                  }>
                    <button class="btn py-1" onClick={() => p.onReceipt(pay.id)}><Icon name="file" />{pay.receiptNo ? "表示・訂正" : "領収書"}</button>
                  </Show>
                  <Show when={!pay.receiptNo && voiding() !== pay.id}>
                    <button class="btn-ghost text-xs" onClick={() => setVoiding(pay.id)}>取消</button>
                  </Show>
                </Show>
              </div>
              <Show when={voiding() === pay.id}>
                <div class="mt-2">
                  <ReasonForm label="入金を取消" placeholder="取消の理由（例：金額の入力誤り）"
                    onSubmit={(reason) => { perform(`${yen(pay.amount)}の入金を取り消しました`, () => voidPayment(p.r.no, pay.id, reason)); setVoiding(undefined); }}
                    onCancel={() => setVoiding(undefined)} />
                </div>
              </Show>
            </div>
          )}
        </For>
        <Show when={p.r.state !== "取消" && balance(p.r) > 0}>
          <div class="bg-stone-50/60 px-4 py-2.5">
            <div class="flex items-center gap-2">
              <input class="field w-32 py-1 tabular-nums" inputmode="numeric" placeholder={String(balance(p.r))} aria-label="入金額" aria-invalid={!!problem()}
                value={amount()} onInput={(e) => setAmount(e.currentTarget.value.replace(/\D/g, ""))} onKeyDown={(e) => e.key === "Enter" && add()} />
              <select class="field w-36 py-1" value={method()} onChange={(e) => setMethod(e.currentTarget.value)} aria-label="支払方法">
                <For each={["現金", "クレジット（端末）", "QR決済", "振込"]}>{(m) => <option>{m}</option>}</For>
              </select>
              <Show when={!amount()}><button class="btn-ghost text-xs" onClick={() => setAmount(String(balance(p.r)))}>未収額を入力</button></Show>
              <button class="btn ml-auto py-1" disabled={!amount() || !!problem()} onClick={add}>入金を記録</button>
            </div>
            <Show when={problem()}><p class="mt-1 text-xs text-rose-600">{problem()}</p></Show>
          </div>
        </Show>
      </section>
      <button class="btn" disabled={p.r.state !== "宿泊完了"} title={p.r.state !== "宿泊完了" ? "チェックアウト後に発行できます" : "モックでは発行しません"}>宿泊証明書</button>
    </div>
  );
}

function Footer(p: { r: Reservation }) {
  const [cancelling, setCancelling] = createSignal(false);
  createEffect(() => { p.r.no; setCancelling(false); });
  const primary = () =>
    p.r.state === "下書き" ? { label: "予約を確定", blocker: confirmBlocker(p.r), run: () => perform("予約を確定しました", () => confirmDraft(p.r.no)) }
    : p.r.state === "確定" ? { label: "チェックイン", blocker: checkInBlocker(p.r), run: () => perform(`${p.r.name}様 チェックイン`, () => checkIn(p.r.no)) }
    : p.r.state === "宿泊中" ? { label: "チェックアウト", blocker: checkOutBlocker(p.r), run: () => perform(`${p.r.name}様 チェックアウト`, () => checkOut(p.r.no)) }
    : undefined;
  const reasonId = createUniqueId();

  return (
    <footer class="border-t border-stone-200 bg-white px-5 py-3">
      <Show when={!cancelling()} fallback={
        <ReasonForm label="予約を取消" placeholder="取消理由（例：お客様都合の日程変更）"
          onSubmit={(reason) => { perform("予約を取り消しました", () => cancelReservation(p.r.no, reason)); setCancelling(false); }} onCancel={() => setCancelling(false)} />
      }>
        <div class="flex items-center gap-2">
          <Show when={primary()}>
            {(a) => (
              <>
                <Show when={p.r.state === "宿泊中" && balance(p.r) > 0} fallback={
                  <button class="btn-primary" disabled={!!a().blocker} aria-describedby={a().blocker ? reasonId : undefined} onClick={a().run}>{a().label}</button>
                }>
                  <button class="btn-primary" onClick={() => setPanelTab("会計")}><Icon name="yen" />精算する</button>
                </Show>
                <Show when={a().blocker}><span id={reasonId} class="text-xs text-stone-600">{a().blocker}</span></Show>
              </>
            )}
          </Show>
          <div class="ml-auto flex gap-2">
            <Show when={!cancelBlocker(p.r, "x")}><button class="btn-ghost text-rose-700" onClick={() => setCancelling(true)}>予約を取消</button></Show>
            <button class="btn" disabled title="モックでは編集できません">編集</button>
            <button class="btn" disabled title="モックではExcelを出力しません">予約票</button>
          </div>
        </div>
      </Show>
    </footer>
  );
}

export default function ReservationPanel() {
  let panel!: HTMLElement;
  let returnFocus: HTMLElement | null = null;
  const [receiptFor, setReceiptFor] = createSignal<string>();
  const r = () => (openNo() ? find(openNo()!) : undefined);
  const close = () => {
    setOpenNo(undefined);
    returnFocus?.focus();
  };
  const onKey = (e: KeyboardEvent) => e.key === "Escape" && r() && !document.querySelector("dialog[open]") && close();
  onMount(() => document.addEventListener("keydown", onKey));
  onCleanup(() => document.removeEventListener("keydown", onKey));
  createEffect(() => {
    if (!openNo()) return;
    if (!panel?.contains(document.activeElement)) returnFocus = document.activeElement as HTMLElement | null;
    queueMicrotask(() => panel?.focus());
  });

  return (
    <Show when={r()}>
      {(res) => (
        // Non-modal on purpose: staff can click another guest in the list and the panel follows.
        <aside ref={panel} tabindex="-1" role="dialog" aria-modal="false" aria-labelledby="panel-title"
          class="fixed top-0 right-0 z-30 flex h-screen w-[34rem] max-w-[calc(100vw-12rem)] flex-col border-l border-stone-200 bg-stone-50 shadow-[-12px_0_32px_-12px_rgb(0_0_0/0.15)] outline-none">
          <header class="border-b border-stone-200 bg-white px-6 pt-5">
            <div class="flex items-start gap-3">
              <div class="min-w-0">
                <div class="flex items-center gap-2"><StateBadge state={res().state} /><span class="font-mono text-xs text-stone-500">{res().no}</span></div>
                <h2 id="panel-title" class="mt-1.5 truncate text-xl font-bold">{res().name || "（氏名未入力）"}<span class="ml-1 text-sm font-normal text-stone-500">様</span></h2>
                <p class="text-sm text-stone-600">{res().kana}</p>
              </div>
              <button class="btn-ghost ml-auto" onClick={close} aria-label="閉じる（Esc）"><Icon name="x" /></button>
            </div>
            <div class="mt-4 grid grid-cols-3 gap-4 text-sm">
              <div><p class="text-xs text-stone-600">日程</p><p class="font-medium tabular-nums">{md(res().checkIn)}（{weekday(res().checkIn)}）〜{md(res().checkOut)}<span class="ml-1 text-xs font-normal text-stone-500">{nights(res().checkIn, res().checkOut)}泊</span></p></div>
              <div><p class="text-xs text-stone-600">部屋</p><p class="font-medium">{res().room ?? <span class="text-amber-700">未割当</span>}<span class="ml-1 text-xs font-normal text-stone-500">{res().roomType}</span></p></div>
              <div><p class="text-xs text-stone-600">人数</p><p class="font-medium">大人{res().adults}{res().children ? `・子${res().children}` : ""}</p></div>
            </div>
            <div class="mt-3 flex gap-1" role="tablist">
              <For each={["概要", "会計", "履歴"] as const}>
                {(t) => (
                  <button role="tab" aria-selected={panelTab() === t} class="-mb-px flex items-center gap-1.5 border-b-2 px-3 py-2 text-sm"
                    classList={{ "border-stone-900 font-medium": panelTab() === t, "border-transparent text-stone-600 hover:text-stone-900": panelTab() !== t }}
                    onClick={() => setPanelTab(t)}>
                    {t}<Show when={t === "会計" && balance(res()) !== 0 && res().state !== "取消"}><span class="h-1.5 w-1.5 rounded-full bg-amber-500" /></Show>
                  </button>
                )}
              </For>
            </div>
          </header>

          <div class="flex-1 overflow-y-auto p-5">
            <Show when={panelTab() === "概要"}><Overview r={res()} /></Show>
            <Show when={panelTab() === "会計"}><Billing r={res()} onReceipt={setReceiptFor} /></Show>
            <Show when={panelTab() === "履歴"}>
              <ol class="space-y-3 border-l border-stone-200 pl-4 text-sm">
                <For each={res().history}>
                  {(h) => (
                    <li class="relative">
                      <span class="absolute top-1.5 -left-[21px] h-2 w-2 rounded-full bg-stone-300" />
                      <p>{h.what}</p><p class="text-xs text-stone-500">{h.at}・{h.who}</p>
                    </li>
                  )}
                </For>
              </ol>
            </Show>
          </div>

          <Footer r={res()} />
          <ReceiptDialog r={res()} payment={res().payments.find((x) => x.id === receiptFor())} onClose={() => setReceiptFor(undefined)} />
        </aside>
      )}
    </Show>
  );
}
