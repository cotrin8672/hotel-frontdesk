import { createEffect, createSignal, For, onCleanup, onMount, Show } from "solid-js";
import type { Draft, Document as Doc, Payment } from "./DraftForm";

const yen = (n: number) => `${n.toLocaleString("ja-JP")}円`;
const md = (s: string) => s ? `${Number(s.slice(5, 7))}/${Number(s.slice(8, 10))}` : "";
const jst = (s: string) => new Date(s).toLocaleString("ja-JP", { timeZone: "Asia/Tokyo", year: "numeric", month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });
const kindLabel = (k: string) => k === "receipt" ? "領収書" : "宿泊証明書";
const DESIGN_OPTIONS = [
  { value: "classic", label: "クラシック" },
  { value: "japanese", label: "和モダン" },
  { value: "contemporary", label: "コンテンポラリー" },
];
const DEFAULT_DESIGN = DESIGN_OPTIONS[0].value;

type Settings = {
  id: number; enabled: boolean; invoice: boolean;
  tax_categories: { name: string; rate: number | null; reduced: boolean }[];
  receipt_note: string; design: string; honorific: string; issue_role: string; void_role: string;
};

export default function Documents(p: { draft: Draft; login: string; admin?: boolean; updated: (d: Draft) => void; expired: () => void }) {
  const [settings, setSettings] = createSignal<Settings>();
  const [loadError, setLoadError] = createSignal("");
  const [error, setError] = createSignal("");
  const [busy, setBusy] = createSignal(false);

  const [mode, setMode] = createSignal<"receipt" | "certificate" | null>(null);
  const [targetPayment, setTargetPayment] = createSignal<Payment>();
  const [targetGuest, setTargetGuest] = createSignal<{ id: number; name: string }>();
  const [recipient, setRecipient] = createSignal("");
  const [note, setNote] = createSignal("");
  const [design, setDesign] = createSignal("");
  const [amounts, setAmounts] = createSignal<string[]>([]);
  const [dialogError, setDialogError] = createSignal("");
  const [previewUrl, setPreviewUrl] = createSignal("");
  const [previewKey, setPreviewKey] = createSignal("");
  const [previewBusy, setPreviewBusy] = createSignal(false);
  const [issueBusy, setIssueBusy] = createSignal(false);
  let previewSeq = 0;

  const [viewerUrl, setViewerUrl] = createSignal("");
  const [viewerTitle, setViewerTitle] = createSignal("");
  const [viewerBusy, setViewerBusy] = createSignal(false);
  let viewerSeq = 0;

  const [voidTarget, setVoidTarget] = createSignal<Doc>();
  const [voidChoice, setVoidChoice] = createSignal("宛名の訂正");
  const [voidOther, setVoidOther] = createSignal("");
  const [voidBusy, setVoidBusy] = createSignal(false);
  const [voidError, setVoidError] = createSignal("");

  let createDialog!: HTMLDialogElement;
  let voidDialog!: HTMLDialogElement;
  let viewerDialog!: HTMLDialogElement;

  const revokePreview = () => { const u = previewUrl(); if (u) URL.revokeObjectURL(u); setPreviewUrl(""); };
  const revokeViewer = () => { const u = viewerUrl(); if (u) URL.revokeObjectURL(u); setViewerUrl(""); };

  onMount(async () => {
    try {
      const res = await fetch("/api/documents/settings", { headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      const s: Settings = await res.json();
      setSettings(s);
      setDesign(s.design || DEFAULT_DESIGN);
    } catch {
      setLoadError("帳票設定を読み込めませんでした。再読み込みしてください。");
    }
  });
  onCleanup(() => { previewSeq++; viewerSeq++; revokePreview(); revokeViewer(); });

  async function reloadSettings() {
    try {
      const res = await fetch("/api/documents/settings", { headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) return;
      const next: Settings = await res.json();
      const changed = JSON.stringify(settings()?.tax_categories ?? []) !== JSON.stringify(next.tax_categories ?? []);
      setSettings(next);
      if (changed && isReceipt()) {
        const cats = next.tax_categories ?? [];
        const total = payAmount();
        setAmounts(cats.map((_, i) => i === 0 ? String(total) : "0"));
      }
    } catch { /* keep existing settings */ }
  }

  const docs = () => p.draft.documents ?? [];
  const confirmedPayments = () => (p.draft.payments ?? []).filter(pay => pay.confirmed && !pay.voided);
  const activeDoc = (kind: "receipt" | "certificate", key: "payment_id" | "guest_id", id: number) =>
    docs().find(d => d.kind === kind && d[key] === id && !d.voided);

  const isReceipt = () => mode() === "receipt";
  const invoice = () => isReceipt() && !!settings()?.invoice && (settings()?.tax_categories?.length ?? 0) > 0;
  const payAmount = () => isReceipt() ? (targetPayment()?.amount ?? 0) : 0;
  const amountsTotal = () => amounts().reduce((sum, v) => sum + (/^[0-9]+$/.test(v.trim()) ? Number(v.trim()) : 0), 0);
  const amountsInvalid = () => amounts().some(v => v.trim() !== "" && !/^[0-9]+$/.test(v.trim()));
  const amountMismatch = () => invoice() && (amountsInvalid() || amountsTotal() !== payAmount());

  const currentKey = () => JSON.stringify({
    kind: mode(), pid: targetPayment()?.id ?? null, gid: targetGuest()?.id ?? null,
    recipient: recipient(), note: isReceipt() ? note() : "", design: design(),
    lines: invoice() ? amounts() : [],
  });
  const previewCurrent = () => !!previewKey() && previewKey() === currentKey() && !!previewUrl();

  function resetDialog() {
    previewSeq++;
    revokePreview();
    setPreviewKey("");
    setDialogError("");
    setPreviewBusy(false);
    setError("");
  }

  async function fetchLatestSettings(): Promise<Settings | undefined> {
    try {
      const res = await fetch("/api/documents/settings", { headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000) });
      if (res.status === 401) { p.expired(); return; }
      if (!res.ok) throw new Error();
      const s: Settings = await res.json();
      setSettings(s);
      return s;
    } catch {
      setError("帳票設定を読み込めませんでした。もう一度お試しください。");
      return;
    }
  }
  async function openReceipt(pay: Payment) {
    if (busy()) return;
    setBusy(true);
    try {
      const s = await fetchLatestSettings();
      if (!s) return;
      setMode("receipt");
      setTargetPayment(pay);
      setTargetGuest(undefined);
      setRecipient(String(p.draft.booker_name ?? ""));
      setNote(s.receipt_note ?? "");
      setDesign(s.design || DEFAULT_DESIGN);
      const cats = s.tax_categories ?? [];
      setAmounts(cats.map((_, i) => i === 0 ? String(pay.amount) : "0"));
      resetDialog();
      createDialog.showModal();
    } finally {
      setBusy(false);
    }
  }
  async function openCertificate(g: { id: number; name: string }) {
    if (busy()) return;
    setBusy(true);
    try {
      const s = await fetchLatestSettings();
      if (!s) return;
      setMode("certificate");
      setTargetPayment(undefined);
      setTargetGuest({ id: g.id, name: g.name });
      setRecipient(g.name || "");
      setNote("");
      setDesign(s.design || DEFAULT_DESIGN);
      setAmounts([]);
      resetDialog();
      createDialog.showModal();
    } finally {
      setBusy(false);
    }
  }
  function closeCreate() {
    resetDialog();
    if (createDialog.open) createDialog.close();
  }

  function formBody(includeIssue: boolean) {
    const body = new URLSearchParams({ kind: mode()!, recipient: recipient(), note: isReceipt() ? note() : "", design: design() });
    if (isReceipt()) body.set("payment_id", String(targetPayment()!.id));
    else body.set("guest_id", String(targetGuest()!.id));
    if (invoice()) {
      const cats = settings()!.tax_categories;
      body.set("lines", JSON.stringify(cats.map((c, i) => ({ name: c.name, amount: Number(amounts()[i]?.trim() || 0) })).filter(l => l.amount > 0)));
    }
    if (includeIssue) {
      body.set("version", String(p.draft.version));
      if (settings()) body.set("settings_id", String(settings()!.id));
    }
    return body;
  }

  async function preview() {
    if (previewBusy() || issueBusy()) return;
    const seq = ++previewSeq;
    const key = currentKey();
    setPreviewBusy(true);
    setDialogError("");
    try {
      const res = await fetch(`/api/reservations/${p.draft.id}/documents/preview`, {
        method: "POST", body: formBody(false), headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 422) {
        const problems: Record<string, string> = await res.json();
        if (seq !== previewSeq) return;
        setDialogError(Object.values(problems).filter(Boolean).join("／") || "入力内容を確認してください");
        return;
      }
      if (res.status === 503) {
        if (seq !== previewSeq) return;
        setDialogError("帳票を作成できませんでした。時間をおいて再度お試しください。");
        return;
      }
      if (!res.ok) throw new Error();
      const blob = await res.blob();
      if (seq !== previewSeq) return;
      const url = URL.createObjectURL(blob);
      if (seq !== previewSeq) { URL.revokeObjectURL(url); return; }
      const old = previewUrl();
      setPreviewUrl(url);
      setPreviewKey(key);
      if (old) URL.revokeObjectURL(old);
    } catch {
      if (seq !== previewSeq) return;
      setDialogError("見本を取得できませんでした。通信を確認してもう一度お試しください。");
    } finally {
      if (seq === previewSeq) setPreviewBusy(false);
    }
  }

  async function issue() {
    if (issueBusy() || previewBusy() || !previewCurrent()) return;
    if (!confirm(`${isReceipt() ? "領収書" : "宿泊証明書"}を発行します。番号が付きます。よろしいですか？`)) return;
    setIssueBusy(true);
    setDialogError("");
    const wasReceipt = isReceipt();
    const payId = targetPayment()?.id;
    const guestId = targetGuest()?.id;
    let issuedDoc: Doc | undefined;
    try {
      const res = await fetch(`/api/reservations/${p.draft.id}/documents`, {
        method: "POST", body: formBody(true), headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 403) { setDialogError("この操作は管理者だけができます"); return; }
      if (res.status === 409) {
        p.updated(await res.json());
        previewSeq++;
        revokePreview();
        setPreviewKey("");
        setPreviewBusy(false);
        setDialogError("内容が更新されました。確認してからもう一度発行してください。");
        await reloadSettings();
        return;
      }
      if (res.status === 422) {
        const problems: Record<string, string> = await res.json();
        if (problems.settings) {
          previewSeq++;
          revokePreview();
          setPreviewKey("");
          setPreviewBusy(false);
          await reloadSettings();
        }
        setDialogError(Object.values(problems).filter(Boolean).join("／") || "入力内容を確認してください");
        return;
      }
      if (!res.ok) throw new Error();
      const next: Draft = await res.json();
      issuedDoc = (next.documents ?? []).filter(d => !d.voided && (wasReceipt ? d.kind === "receipt" && d.payment_id === payId : d.kind === "certificate" && d.guest_id === guestId))
        .sort((a, b) => b.id - a.id)[0];
      p.updated(next);
      closeCreate();
      if (issuedDoc) await showSaved(issuedDoc);
    } catch {
      setDialogError("処理結果が不明です。再読み込みして発行履歴を確認してください。");
    } finally {
      setIssueBusy(false);
    }
  }

  async function fetchPdf(url: string): Promise<Blob | "expired" | "forbidden" | null> {
    const res = await fetch(url, { headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000) });
    if (res.status === 401) { p.expired(); return "expired"; }
    if (res.status === 403) return "forbidden";
    if (!res.ok) return null;
    return await res.blob();
  }

  async function openViewer(url: string, title: string, onFail: (msg: string) => void) {
    if (viewerBusy()) return;
    const seq = ++viewerSeq;
    setViewerBusy(true);
    try {
      const blob = await fetchPdf(url);
      if (seq !== viewerSeq) return;
      if (blob === "expired" || blob === null) { onFail("PDFを取得できませんでした。通信を確認してください。"); return; }
      if (blob === "forbidden") { onFail("この操作は管理者だけができます"); return; }
      const u = URL.createObjectURL(blob);
      if (seq !== viewerSeq) { URL.revokeObjectURL(u); return; }
      const old = viewerUrl();
      setViewerUrl(u);
      setViewerTitle(title);
      if (old) URL.revokeObjectURL(old);
      if (!viewerDialog.open) viewerDialog.showModal();
    } catch {
      if (seq !== viewerSeq) return;
      onFail("PDFを取得できませんでした。通信を確認してください。");
    } finally {
      if (seq === viewerSeq) setViewerBusy(false);
    }
  }
  const showSaved = (d: Doc) => openViewer(`/api/documents/${d.id}/pdf`, `${kindLabel(d.kind)} ${d.number}`, () => setError("発行は完了しました。PDFを表示できませんでした。発行履歴から開いてください。"));
  const viewDoc = (d: Doc) => openViewer(`/api/documents/${d.id}/pdf`, `${kindLabel(d.kind)} ${d.number}`, setError);
  function closeViewer() {
    viewerSeq++;
    revokeViewer();
    if (viewerDialog.open) viewerDialog.close();
  }

  function openVoid(d: Doc) {
    setVoidTarget(d);
    setVoidChoice("宛名の訂正");
    setVoidOther("");
    setVoidError("");
    voidDialog.showModal();
  }
  function closeVoid() {
    setVoidTarget(undefined);
    voidDialog.close();
  }
  async function voidDoc() {
    const target = voidTarget();
    if (!target || voidBusy()) return;
    const reason = voidChoice() === "その他" ? voidOther().trim() : voidChoice();
    if (!reason) { setVoidError("失効の理由を入力してください"); return; }
    if (!confirm(`${kindLabel(target.kind)} ${target.number} を失効します。よろしいですか？`)) return;
    setVoidBusy(true);
    setVoidError("");
    try {
      const res = await fetch(`/api/reservations/${p.draft.id}/documents/${target.id}/void`, {
        method: "POST", body: new URLSearchParams({ version: String(p.draft.version), reason }), headers: { "X-Staff-ID": p.login }, signal: AbortSignal.timeout(30000),
      });
      if (res.status === 401) return p.expired();
      if (res.status === 403) { setVoidError("この操作は管理者だけができます"); return; }
      if (res.status === 409) {
        p.updated(await res.json());
        setVoidError("内容が更新されました。確認してからもう一度失効してください。");
        return;
      }
      if (res.status === 422) {
        const problems: Record<string, string> = await res.json();
        setVoidError(Object.values(problems).filter(Boolean).join("／") || "入力内容を確認してください");
        return;
      }
      if (!res.ok) throw new Error();
      p.updated(await res.json());
      closeVoid();
    } catch {
      setVoidError("処理結果が不明です。再読み込みして発行履歴を確認してください。");
    } finally {
      setVoidBusy(false);
    }
  }

  return (
    <article class="mt-3">
      <h3>帳票</h3>
      <Show when={loadError()}><p role="alert">{loadError()}</p></Show>
      <Show when={error()}><p role="alert">{error()}</p></Show>

      <Show when={settings()} fallback={<p class="text-sm text-stone-500">帳票設定を読み込み中…</p>}>
        <section class="panel mt-3 divide-y divide-stone-100 text-sm">
          <div class="px-4 py-2.5">
            <h4 class="font-semibold">領収書</h4>
            <Show when={confirmedPayments().length} fallback={<p class="mt-1 text-stone-500">確認済みの入金はありません</p>}>
              <For each={confirmedPayments()}>{pay => {
                const doc = () => activeDoc("receipt", "payment_id", pay.id);
                return (
                  <div class="mt-2 flex flex-wrap items-center gap-3">
                    <div class="flex-1 tabular-nums">
                      <span>{pay.paid_on}</span><span class="ml-2">{pay.method}</span><span class="ml-2 font-medium">{yen(pay.amount)}</span>
                      <Show when={doc()}>{(d) => <span class="ml-2 text-xs text-stone-600">{d().number}</span>}</Show>
                    </div>
                    <Show when={doc()} fallback={
                      <button type="button" class="btn py-1" disabled={busy()} onClick={() => void openReceipt(pay)}>領収書を作成</button>
                    }>
                      {(d) => <>
                        <button type="button" class="btn py-1" disabled={viewerBusy()} onClick={() => viewDoc(d())}>PDFを表示</button>
                        <button type="button" class="btn-ghost text-xs" disabled={busy()} onClick={() => openVoid(d())}>失効</button>
                      </>}
                    </Show>
                  </div>
                );
              }}</For>
            </Show>
          </div>

          <div class="px-4 py-2.5">
            <h4 class="font-semibold">宿泊証明書</h4>
            <Show when={p.draft.state === "completed"} fallback={<p class="mt-1 text-stone-500">チェックアウト後に発行できます</p>}>
              <Show when={p.draft.guests?.length} fallback={<p class="mt-1 text-stone-500">宿泊者がいません</p>}>
                <For each={p.draft.guests}>{g => {
                  const doc = () => activeDoc("certificate", "guest_id", g.id);
                  return (
                    <div class="mt-2 flex flex-wrap items-center gap-3">
                      <div class="flex-1">
                        <span>{g.name}</span>
                        <Show when={doc()}>{(d) => <span class="ml-2 text-xs text-stone-600">{d().number}</span>}</Show>
                      </div>
                      <Show when={doc()} fallback={
                        <button type="button" class="btn py-1" disabled={busy()} onClick={() => void openCertificate(g)}>宿泊証明書を作成</button>
                      }>
                        {(d) => <>
                          <button type="button" class="btn py-1" disabled={viewerBusy()} onClick={() => viewDoc(d())}>PDFを表示</button>
                          <button type="button" class="btn-ghost text-xs" disabled={busy()} onClick={() => openVoid(d())}>失効</button>
                        </>}
                      </Show>
                    </div>
                  );
                }}</For>
              </Show>
            </Show>
          </div>
        </section>

        <section class="panel mt-3 p-4">
          <h4 class="text-sm font-semibold">発行履歴</h4>
          <Show when={docs().length} fallback={<p class="mt-1 text-sm text-stone-500">発行した帳票はまだありません</p>}>
            <div class="mt-2 divide-y divide-stone-100 text-sm">
              <For each={docs()}>{d => (
                <div class="flex flex-wrap items-center gap-3 py-1.5" classList={{ "text-stone-500": d.voided }}>
                  <span class="w-20">{kindLabel(d.kind)}</span>
                  <span class="tabular-nums">{d.number}</span>
                  <span class="flex-1">{d.recipient}
                    <Show when={d.voided}><span class="ml-2 text-xs">失効：{d.void_reason}</span></Show>
                  </span>
                  <span class="text-xs tabular-nums">{jst(d.issued_at)}</span>
                  <span class="text-xs">{d.staff}</span>
                  <button type="button" class="btn-ghost text-xs" disabled={viewerBusy()} onClick={() => viewDoc(d)}>PDFを表示</button>
                </div>
              )}</For>
            </div>
          </Show>
        </section>
      </Show>

      <dialog ref={createDialog} onClose={closeCreate} onCancel={e => { if (issueBusy()) e.preventDefault(); }} aria-labelledby="create-doc-title" class="m-auto rounded-2xl bg-white p-0 shadow-2xl" style={{ width: "min(95vw, 64rem)", "max-width": "95vw", "max-height": "92vh", overflow: "hidden" }}>
        <div class="flex max-h-[92vh] flex-col p-5">
          <div class="flex items-center gap-2">
            <h3 id="create-doc-title" class="font-semibold">{isReceipt() ? "領収書" : "宿泊証明書"}を作成</h3>
            <button type="button" class="btn-ghost ml-auto text-xs" disabled={issueBusy()} onClick={closeCreate} aria-label="閉じる">閉じる</button>
          </div>
          <Show when={dialogError()}><p role="alert" class="mt-2 text-sm text-rose-700">{dialogError()}</p></Show>
          <div class="mt-3 flex min-h-0 flex-1 flex-col gap-4 lg:flex-row">
            <div class="h-[65vh] min-w-0 flex-1 rounded-lg bg-stone-100 p-3">
              <Show when={previewUrl()} fallback={<p class="p-4 text-sm text-stone-500">見本を表示すると、ここに出ます</p>}>
                <iframe src={previewUrl()} title={`${isReceipt() ? "領収書" : "宿泊証明書"}の見本`} class="h-full w-full rounded bg-white" />
              </Show>
            </div>
            <div class="flex h-[65vh] flex-col gap-3 text-sm lg:w-80 lg:shrink-0">
              <div class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pr-1">
              <label>宛名
                <input type="text" class="w-full" maxlength={200} value={recipient()} disabled={issueBusy()} onInput={e => setRecipient(e.currentTarget.value)} />
              </label>
              <Show when={isReceipt()}>
                <label>但し書き
                  <input type="text" class="w-full" maxlength={200} value={note()} disabled={issueBusy()} onInput={e => setNote(e.currentTarget.value)} />
                </label>
              </Show>
              <label>デザイン
                <select class="w-full" value={design()} disabled={issueBusy()} onChange={e => setDesign(e.currentTarget.value)}>
                  <For each={DESIGN_OPTIONS}>{d => <option value={d.value}>{d.label}</option>}</For>
                </select>
              </label>
              <Show when={isReceipt()}>
                <p class="text-xs text-stone-600">入金額：{yen(payAmount())}</p>
              </Show>
              <Show when={invoice()}>
                <div>
                  <p class="font-medium">税区分ごとの金額</p>
                  <For each={settings()!.tax_categories}>{(cat, i) => (
                    <label class="mt-1 block">
                      <span class="block" style={{ "overflow-wrap": "normal" }}>{cat.name}{cat.rate != null ? `（${cat.rate}%）` : ""}</span>
                      <span class="mt-1 flex items-center gap-2">
                        <input type="text" inputMode="numeric" class="w-24 text-right tabular-nums" disabled={issueBusy()}
                          value={amounts()[i()] ?? "0"} onInput={e => setAmounts(cur => cur.map((v, j) => j === i() ? e.currentTarget.value : v))} />
                        <span>円</span>
                      </span>
                    </label>
                  )}</For>
                  <Show when={amountMismatch()}>
                    <p class="mt-1 text-xs text-amber-700" role="alert">税区分ごとの金額の合計が入金額（{yen(payAmount())}）と一致しません</p>
                  </Show>
                </div>
              </Show>
              </div>
              <div class="shrink-0 space-y-2">
                <button type="button" class="btn w-full" disabled={previewBusy() || issueBusy() || (invoice() && amountMismatch())} onClick={() => void preview()}>
                  {previewBusy() ? "取得中…" : "見本を表示"}
                </button>
                <Show when={settings()?.enabled} fallback={<p class="rounded-lg bg-stone-100 px-3 py-2 text-xs text-stone-700">正式発行は、管理者が帳票設定でオンにすると使えます</p>}>
                  <button type="button" class="btn-primary w-full" disabled={!previewCurrent() || previewBusy() || issueBusy() || !recipient().trim()} onClick={() => void issue()}>
                    {issueBusy() ? "発行中…" : "発行"}
                  </button>
                  <Show when={!previewCurrent() && !previewBusy()}>
                    <p class="text-xs text-stone-500">見本を表示すると発行できます（入力変更後はもう一度見本を表示してください）</p>
                  </Show>
                </Show>
              </div>
            </div>
          </div>
        </div>
      </dialog>

      <dialog ref={voidDialog} onClose={() => setVoidTarget(undefined)} aria-labelledby="void-doc-title" class="m-auto w-[28rem] max-w-[95vw] rounded-2xl bg-white p-0 shadow-2xl">
        <div class="p-5 text-sm">
          <h3 id="void-doc-title" class="font-semibold">帳票を失効</h3>
          <Show when={voidTarget()}>
            {(d) => <p class="mt-1 text-stone-600">{kindLabel(d().kind)} {d().number}（{d().recipient}）</p>}
          </Show>
          <Show when={voidError()}><p role="alert" class="mt-2 text-rose-700">{voidError()}</p></Show>
          <label class="mt-3 block">失効の理由
            <select class="w-full" value={voidChoice()} disabled={voidBusy()} onChange={e => setVoidChoice(e.currentTarget.value)}>
              <option value="宛名の訂正">宛名の訂正</option>
              <option value="金額の誤り">金額の誤り</option>
              <option value="その他">その他</option>
            </select>
          </label>
          <Show when={voidChoice() === "その他"}>
            <label class="mt-2 block">理由（必須）
              <input type="text" class="w-full" maxlength={200} value={voidOther()} disabled={voidBusy()} onInput={e => setVoidOther(e.currentTarget.value)} />
            </label>
          </Show>
          <div class="mt-4 flex justify-end gap-2">
            <button type="button" class="btn-ghost" disabled={voidBusy()} onClick={closeVoid}>やめる</button>
            <button type="button" class="btn-primary" disabled={voidBusy() || (voidChoice() === "その他" && !voidOther().trim())} onClick={() => void voidDoc()}>
              {voidBusy() ? "送信中…" : "失効する"}
            </button>
          </div>
        </div>
      </dialog>

      <dialog ref={viewerDialog} onClose={closeViewer} aria-labelledby="view-doc-title" class="m-auto rounded-2xl bg-white p-0 shadow-2xl" style={{ width: "min(95vw, 64rem)", "max-width": "95vw", "max-height": "92vh" }}>
        <div class="p-4">
          <div class="flex items-center gap-2">
            <h3 id="view-doc-title" class="font-semibold">{viewerTitle()}</h3>
            <button type="button" class="btn-ghost ml-auto text-xs" onClick={closeViewer} aria-label="閉じる">閉じる</button>
          </div>
          <Show when={viewerUrl()}>
            <iframe src={viewerUrl()} title={`${viewerTitle()}のPDF`} class="mt-3 h-[36rem] w-full rounded bg-stone-100" />
          </Show>
        </div>
      </dialog>
    </article>
  );
}
