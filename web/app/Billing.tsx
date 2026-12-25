import { createEffect, createSignal, For, onCleanup, onMount, Show } from "solid-js";
import type { Draft } from "./DraftForm";

const today = () => new Intl.DateTimeFormat("sv-SE", { timeZone: "Asia/Tokyo" }).format(new Date());
const yen = (n: number) => `${n.toLocaleString("ja-JP")}円`;
const md = (s: string) => s ? `${Number(s.slice(5, 7))}/${Number(s.slice(8, 10))}` : "";

export default function Billing(p: { draft: Draft; login: string; updated: (d: Draft) => void; expired: () => void; onEditing: (editing: boolean) => void }) {
  const [methods, setMethods] = createSignal<string[]>([]);
  const [amount, setAmount] = createSignal("");
  const [paidOn, setPaidOn] = createSignal(today());
  const [method, setMethod] = createSignal("");
  const [reference, setReference] = createSignal("");
  const [confirmed, setConfirmed] = createSignal(true);
  const [voiding, setVoiding] = createSignal<number>();
  const [voidReason, setVoidReason] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");

  onMount(async () => {
    try {
      const res = await fetch("/api/settings", { headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(8000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      const data = await res.json();
      const names: string[] = (data.methods ?? [])
        .filter((m: { name: string; active: boolean }) => m.active)
        .map((m: { name: string }) => m.name);
      setMethods(names);
      if (names.length && !names.includes(method())) setMethod(names[0]);
    } catch {
      setError("支払方法を読み込めませんでした。再読み込みしてください。");
    }
  });

  const balance = () => p.draft.balance;
  const amountNumber = (): number | null => {
    const raw = amount().replace(/[０-９，]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xfee0)).trim();
    if (!raw) return null;
    if (!/^[0-9]+$/.test(raw) && !/^[0-9]{1,3}(,[0-9]{3})+$/.test(raw)) return null;
    const n = Number(raw.replace(/,/g, ""));
    return Number.isSafeInteger(n) && n >= 1 ? n : null;
  };
  const amountInvalid = () => amount() !== "" && amountNumber() == null;
  const over = () => { const n = amountNumber(); return n != null && balance() != null && n > balance()!; };
  createEffect(() => p.onEditing(!!amount() || !!reference() || !!voidReason()));
  createEffect(() => {
    const id = voiding();
    if (id == null) return;
    if (p.draft.payments?.some(pay => pay.id === id && pay.voided)) {
      setVoiding(undefined);
      setVoidReason("");
    }
  });
  onCleanup(() => p.onEditing(false));

  async function send(path: string, body: URLSearchParams, onSuccess?: () => void) {
    if (busy()) return;
    setBusy(true);
    setError("");
    try {
      const res = await fetch(`/api/reservations/${p.draft.id}/payments${path}`, {
        method: "POST", body, headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(10000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 409) {
        p.updated(await res.json());
        setError("別の担当者が更新しました。最新の内容を確認してください。");
        return;
      }
      if (res.status === 422) {
        const problems: Record<string, string> = await res.json();
        setError(Object.values(problems).filter(Boolean).join("／") || "入力内容を確認してください");
        return;
      }
      if (!res.ok) throw new Error();
      p.updated(await res.json());
      onSuccess?.();
    } catch {
      setError("処理結果が不明です。再読み込みして入金の一覧を確認してください。");
    } finally {
      setBusy(false);
    }
  }

  const add = () => {
    const n = amountNumber();
    if (n == null || !paidOn() || !method()) return;
    const body = new URLSearchParams({
      version: String(p.draft.version), amount: String(n), paid_on: paidOn(),
      method: method(), reference: reference(), confirmed: confirmed() ? "true" : "false",
    });
    void send("", body, () => { setAmount(""); setReference(""); });
  };
  const confirmPayment = (id: number) =>
    void send(`/${id}/confirm`, new URLSearchParams({ version: String(p.draft.version) }));
  const voidPayment = (id: number) =>
    void send(`/${id}/void`, new URLSearchParams({ version: String(p.draft.version), reason: voidReason() }),
      () => { setVoiding(undefined); setVoidReason(""); });

  return (
    <article class="mt-3">
      <fieldset disabled={busy()} style="margin:0;padding:0;border:0;min-width:0">
      <h3>会計</h3>
      <Show when={error()}><p role="alert">{error()}</p></Show>
      <section class="panel flex divide-x divide-stone-100 text-center">
        <div class="flex-1 p-3">
          <p class="text-xs text-stone-600">宿泊料金</p>
          <p class="mt-0.5 font-semibold tabular-nums">{p.draft.charge == null ? "—" : yen(p.draft.charge)}</p>
        </div>
        <div class="flex-1 p-3">
          <p class="text-xs text-stone-600">入金確認済</p>
          <p class="mt-0.5 font-semibold tabular-nums">{yen(p.draft.paid ?? 0)}</p>
        </div>
        <div class="flex-1 p-3">
          <p class="text-xs text-stone-600">{balance() != null && balance()! < 0 ? "過入金" : "未収"}</p>
          <p class="mt-0.5 font-semibold tabular-nums"
            classList={{ "text-amber-700": balance() != null && balance()! > 0, "text-rose-700": balance() != null && balance()! < 0 }}>
            {balance() == null ? "—" : yen(Math.abs(balance()!))}
          </p>
        </div>
      </section>

      <section class="panel mt-3 divide-y divide-stone-100 text-sm">
        <For each={p.draft.payments ?? []} fallback={<p class="p-4 text-stone-500">入金はまだありません</p>}>
          {(pay) => (
            <div class="px-4 py-2.5">
              <div class="flex items-center gap-3" classList={{ "text-stone-500": pay.voided }}>
                <div class="flex-1">
                  <p class="font-medium tabular-nums" classList={{ "line-through": pay.voided }}>
                    {yen(pay.amount)}<span class="ml-2 text-xs font-normal text-stone-500">{md(pay.paid_on)}・{pay.method}</span>
                  </p>
                  <Show when={pay.reference}><p class="text-xs text-stone-600">参照番号 {pay.reference}</p></Show>
                  <Show when={pay.voided}><p class="text-xs">取消済み{pay.void_reason ? `（${pay.void_reason}）` : ""}</p></Show>
                </div>
                <Show when={!pay.voided}>
                  <Show when={!pay.confirmed}>
                    <button type="button" class="btn py-1" disabled={busy()} aria-label={`${md(pay.paid_on)} ${pay.method} ${yen(pay.amount)} の入金を確認`} onClick={() => confirmPayment(pay.id)}>入金を確認</button>
                  </Show>
                  <Show when={voiding() !== pay.id}>
                    <button type="button" class="btn-ghost text-xs" disabled={busy()} aria-label={`${md(pay.paid_on)} ${pay.method} ${yen(pay.amount)} の入金を取消`}
                      onClick={() => { setVoiding(pay.id); setVoidReason(""); }}>取消</button>
                  </Show>
                </Show>
              </div>
              <Show when={voiding() === pay.id && !pay.voided}>
                <div class="mt-2 flex flex-wrap items-center gap-2">
                  <input type="text" class="w-48" maxlength={200} placeholder="取消理由（任意）" aria-label="取消理由"
                    value={voidReason()} onInput={e => setVoidReason(e.currentTarget.value)} />
                  <button type="button" class="btn py-1" disabled={busy()} aria-label={`${md(pay.paid_on)} ${pay.method} ${yen(pay.amount)} の入金を取消`} onClick={() => voidPayment(pay.id)}>入金を取消</button>
                  <button type="button" class="btn-ghost text-xs" disabled={busy()}
                    onClick={() => { setVoiding(undefined); setVoidReason(""); }}>やめる</button>
                </div>
              </Show>
            </div>
          )}
        </For>
      </section>

      <section class="panel mt-3 p-4">
        <h4 class="text-sm font-semibold">入金を記録</h4>
        <div class="mt-2 flex flex-wrap items-end gap-3">
          <label>入金額（円）
            <div class="flex items-center gap-2">
              <input type="text" inputMode="numeric" class="w-32 text-right tabular-nums" placeholder="0"
                value={amount()} onInput={e => setAmount(e.currentTarget.value)} />
              <Show when={!amount() && balance() != null && balance()! > 0}>
                <button type="button" class="btn-ghost text-xs" onClick={() => setAmount(String(balance()!))}>未収額を入力</button>
              </Show>
            </div>
          </label>
          <label>入金日
            <input type="date" value={paidOn()} onInput={e => setPaidOn(e.currentTarget.value)} />
          </label>
          <label>支払方法
            <select value={method()} onChange={e => setMethod(e.currentTarget.value)}>
              <For each={methods()}>{m => <option value={m}>{m}</option>}</For>
            </select>
          </label>
          <label>参照番号（任意）
            <input type="text" maxlength={100} value={reference()} onInput={e => setReference(e.currentTarget.value)} />
          </label>
          <label class="flex items-center gap-1">
            <input type="checkbox" checked={confirmed()} onChange={e => setConfirmed(e.currentTarget.checked)} />入金確認済み
          </label>
          <button type="button" class="btn-primary" disabled={busy() || amountNumber() == null || !paidOn() || !method()} onClick={add}>入金を記録</button>
        </div>
        <p class="mt-1 text-xs text-stone-500">カード番号は入力しないでください</p>
        <Show when={amountInvalid()}><p class="mt-1 text-xs text-amber-700" role="alert">1以上の整数で入力してください</p></Show>
        <Show when={over()}><p class="mt-1 text-xs text-amber-700" role="alert">未収額を超えます</p></Show>
      </section>
      </fieldset>
    </article>
  );
}
