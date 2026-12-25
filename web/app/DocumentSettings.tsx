import { createMemo, createSignal, For, Show } from "solid-js";
import { createStore, unwrap } from "solid-js/store";

type Tax = { name: string; rate: string; reduced: boolean };
type Rounding = "floor" | "round" | "ceil";
type Design = "classic" | "japanese" | "contemporary";
type Role = "staff" | "admin";
type Form = {
  id: number | null;
  enabled: boolean;
  facility_name: string;
  issuer_name: string;
  address: string;
  phone: string;
  invoice: boolean;
  registration_no: string;
  registration_from: string;
  registration_until: string;
  tax_categories: Tax[];
  rounding: Rounding;
  honorific: string;
  receipt_note: string;
  receipt_prefix: string;
  certificate_prefix: string;
  certificate_text: string;
  design: Design;
  issue_role: Role;
  void_role: Role;
};

type Server = {
  id: number;
  enabled: boolean;
  facility_name: string;
  issuer_name: string;
  address: string;
  phone: string;
  invoice: boolean;
  registration_no: string;
  registration_from: string | null;
  registration_until: string | null;
  tax_categories: { name: string; rate: number | null; reduced: boolean }[];
  rounding: Rounding;
  honorific: string;
  receipt_note: string;
  receipt_prefix: string;
  certificate_prefix: string;
  certificate_text: string;
  design: Design;
  issue_role: Role;
  void_role: Role;
};

const fieldLabels: Record<string, string> = {
  enabled: "この設定で正式に発行する",
  facility_name: "施設名",
  issuer_name: "発行者名（法人名）",
  address: "住所",
  phone: "電話",
  invoice: "適格請求書（インボイス）対応",
  registration_no: "登録番号",
  registration_from: "適用開始日",
  registration_until: "適用終了日",
  tax_categories: "税区分",
  rounding: "端数処理",
  honorific: "敬称",
  receipt_note: "但し書きの初期値",
  receipt_prefix: "番号の接頭辞（領収書）",
  certificate_prefix: "番号の接頭辞（宿泊証明書）",
  certificate_text: "証明文",
  design: "デザイン",
  issue_role: "発行できる人",
  void_role: "失効できる人",
};

function display(key: string, value: unknown): string {
  if (key === "tax_categories") {
    const cats = (value ?? []) as Tax[];
    return cats.map(c => `${c.name || "（無名）"}${c.rate.trim() === "" ? "・対象外" : `・${c.rate}%`}${c.reduced ? "・軽減" : ""}`).join("、") || "なし";
  }
  if (typeof value === "boolean") return value ? "オン" : "オフ";
  const maps: Record<string, Record<string, string>> = {
    design: { classic: "クラシック", japanese: "和モダン", contemporary: "コンテンポラリー" },
    rounding: { floor: "切り捨て", round: "四捨五入", ceil: "切り上げ" },
    issue_role: { staff: "受付スタッフ全員", admin: "管理者だけ" },
    void_role: { staff: "受付スタッフ全員", admin: "管理者だけ" },
  };
  const text = String(value ?? "");
  if (maps[key]) return maps[key][text] ?? text;
  return text === "" ? "（空欄）" : text;
}

function errorLabel(key: string): string {
  if (key.startsWith("tax_categories.")) {
    const [, idx, part] = key.split(".");
    return `税区分${Number(idx) + 1}の${part === "rate" ? "税率" : "名前"}`;
  }
  return fieldLabels[key] ?? key;
}

const empty: Form = {
  id: null,
  enabled: false,
  facility_name: "",
  issuer_name: "",
  address: "",
  phone: "",
  invoice: false,
  registration_no: "",
  registration_from: "",
  registration_until: "",
  tax_categories: [],
  rounding: "floor",
  honorific: "様",
  receipt_note: "",
  receipt_prefix: "R",
  certificate_prefix: "C",
  certificate_text: "",
  design: "classic",
  issue_role: "staff",
  void_role: "admin",
};

function fromServer(s: Server): Form {
  return {
    id: s.id,
    enabled: !!s.enabled,
    facility_name: s.facility_name ?? "",
    issuer_name: s.issuer_name ?? "",
    address: s.address ?? "",
    phone: s.phone ?? "",
    invoice: !!s.invoice,
    registration_no: s.registration_no ?? "",
    registration_from: s.registration_from ? String(s.registration_from).slice(0, 10) : "",
    registration_until: s.registration_until ? String(s.registration_until).slice(0, 10) : "",
    tax_categories: (s.tax_categories ?? []).map(c => ({
      name: c.name ?? "",
      rate: c.rate == null ? "" : String(c.rate),
      reduced: !!c.reduced,
    })),
    rounding: s.rounding ?? "floor",
    honorific: s.honorific ?? "",
    receipt_note: s.receipt_note ?? "",
    receipt_prefix: s.receipt_prefix ?? "",
    certificate_prefix: s.certificate_prefix ?? "",
    certificate_text: s.certificate_text ?? "",
    design: s.design ?? "classic",
    issue_role: s.issue_role ?? "staff",
    void_role: s.void_role ?? "admin",
  };
}

export default function DocumentSettings(p: { login: string; expired: () => void }) {
  const [form, setForm] = createStore<Form>({ ...empty, tax_categories: [] });
  const [saved, setSaved] = createSignal("");
  const [loaded, setLoaded] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [notice, setNotice] = createSignal("");
  const [success, setSuccess] = createSignal("");
  const [errors, setErrors] = createSignal<Record<string, string>>({});
  const [conflict, setConflict] = createSignal(false);
  const [latest, setLatest] = createSignal<Form | null>(null);
  const headers = { "X-Staff-ID": p.login };

  const snapshot = () => JSON.stringify(unwrap(form));
  const dirty = createMemo(() => loaded() && snapshot() !== saved());
  const alert = (key: string) => <Show when={errors()[key]}><p role="alert">{errors()[key]}</p></Show>;

  async function load() {
    setBusy(true);
    setNotice("");
    setErrors({});
    setConflict(false);
    setLatest(null);
    try {
      const res = await fetch("/api/documents/settings", { headers, signal: AbortSignal.timeout(5000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      const f = fromServer(await res.json());
      setForm(f);
      setSaved(JSON.stringify(f));
      setLoaded(true);
      setSuccess("");
    } catch {
      setNotice("読み込みに失敗しました。再読み込みしてください。");
    } finally {
      setBusy(false);
    }
  }
  void load();

  async function submit(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
    e.preventDefault();
    if (busy()) return;
    setBusy(true);
    setNotice("");
    setSuccess("");
    setErrors({});
    setConflict(false);
    setLatest(null);
    const f = unwrap(form);
    const values = new URLSearchParams();
    values.set("id", f.id == null ? "" : String(f.id));
    values.set("enabled", f.enabled ? "true" : "false");
    values.set("facility_name", f.facility_name);
    values.set("issuer_name", f.issuer_name);
    values.set("address", f.address);
    values.set("phone", f.phone);
    values.set("invoice", f.invoice ? "true" : "false");
    values.set("registration_no", f.registration_no);
    values.set("registration_from", f.registration_from);
    values.set("registration_until", f.registration_until);
    values.set("tax_categories", JSON.stringify(f.tax_categories.map(c => ({
      name: c.name,
      rate: c.rate.trim() === "" ? null : Number(c.rate),
      reduced: c.reduced,
    }))));
    values.set("rounding", f.rounding);
    values.set("honorific", f.honorific);
    values.set("receipt_note", f.receipt_note);
    values.set("receipt_prefix", f.receipt_prefix);
    values.set("certificate_prefix", f.certificate_prefix);
    values.set("certificate_text", f.certificate_text);
    values.set("design", f.design);
    values.set("issue_role", f.issue_role);
    values.set("void_role", f.void_role);
    try {
      const res = await fetch("/api/documents/settings", { method: "POST", headers, body: values, signal: AbortSignal.timeout(10000) });
      if (res.status === 401) { p.expired(); return; }
      if (res.status === 422) {
        const body = await res.json().catch(() => ({}));
        setErrors(body && typeof body === "object" ? body : {});
        if (!Object.keys(body ?? {}).length) setNotice("入力内容を確認してください");
        return;
      }
      if (res.status === 403) { setNotice("この操作は管理者だけができます"); return; }
      if (res.status === 409) {
        const body = await res.json().catch(() => null);
        setConflict(true);
        if (body && typeof body === "object" && "id" in body) {
          const f2 = fromServer(body as Server);
          setLatest(f2);
          setForm("id", f2.id);
        }
        return;
      }
      if (!res.ok) throw new Error();
      try {
        const f2 = fromServer(await res.json());
        setForm(f2);
        setSaved(JSON.stringify(f2));
      } catch {
        setSaved(snapshot());
      }
      setSuccess("保存しました。");
    } catch {
      setNotice("保存結果が不明です。再読み込みして確認してください。");
    } finally {
      setBusy(false);
    }
  }

  function addTax() {
    setForm("tax_categories", list => [...list, { name: "", rate: "", reduced: false }]);
  }
  function removeTax(idx: number) {
    setForm("tax_categories", list => list.filter((_, i) => i !== idx));
  }

  const errorEntries = () => Object.entries(errors());
  const errorHref = (key: string) => {
    if (key.startsWith("tax_categories.")) {
      const idx = Number(key.split(".")[1]);
      return form.tax_categories[idx] ? `#doc-${key}` : "#doc-tax_categories";
    }
    if (!form.invoice && ["registration_no", "registration_from", "registration_until"].includes(key)) return "#doc-invoice";
    return `#doc-${key}`;
  };
  const conflictEntries = createMemo(() => {
    const l = latest();
    if (!l) return [];
    return (Object.keys(fieldLabels) as (keyof Form)[])
      .filter(k => JSON.stringify(l[k]) !== JSON.stringify(unwrap(form)[k]))
      .map(k => ({ key: k, label: fieldLabels[k as string], latest: display(k, l[k]), current: display(k, unwrap(form)[k]) }));
  });

  return (
    <>
      <h1 class="mt-8">帳票設定（領収書・宿泊証明書）</h1>
      <Show when={notice()}><p role="alert">{notice()}</p></Show>
      <Show when={success()}><p role="status">{success()}</p></Show>
      <Show when={dirty()}><p class="text-sm text-amber-700">未保存の変更があります</p></Show>
      <Show when={conflict()}>
        <div class="mt-3 rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900" role="alert">
          <p>ほかの管理者が変更しました。最新の内容と違う項目を確認してください。</p>
          <Show when={latest()}>
            <ul class="mt-1 list-inside list-disc">
              <For each={conflictEntries()}>{e => <li>{e.label}：最新「{e.latest}」／入力中「{e.current}」</li>}</For>
            </ul>
          </Show>
          <button type="button" class="mt-2" disabled={busy()} onClick={() => {
            if (confirm("入力中の内容を破棄して最新の設定を読み込みますか？")) void load();
          }}>最新の設定を読み込む</button>
        </div>
      </Show>
      <Show when={errorEntries().length}>
        <div class="mt-3 rounded-lg border border-rose-300 bg-rose-50 p-3 text-sm text-rose-900" role="alert">
          <p>入力内容に誤りがあります。</p>
          <ul class="mt-1 list-inside list-disc">
            <For each={errorEntries()}>{([key, msg]) => <li><a href={errorHref(key)}>{errorLabel(key)}：{msg}</a></li>}</For>
          </ul>
        </div>
      </Show>
      <Show when={loaded()} fallback={<p>読み込み中…</p>}>
        <form method="post" onSubmit={submit}>
          <fieldset disabled={busy()}>
            <input type="hidden" name="id" value={form.id ?? ""} />
            <article class="mt-3">
              <h2>発行者</h2>
              <div class="grid">
                <label>施設名
                  <input id="doc-facility_name" name="facility_name" value={form.facility_name} onInput={e => setForm("facility_name", e.currentTarget.value)} />
                  {alert("facility_name")}
                </label>
                <label>発行者名（法人名）
                  <input id="doc-issuer_name" name="issuer_name" value={form.issuer_name} onInput={e => setForm("issuer_name", e.currentTarget.value)} />
                  {alert("issuer_name")}
                </label>
                <label>住所
                  <input id="doc-address" name="address" value={form.address} onInput={e => setForm("address", e.currentTarget.value)} />
                  {alert("address")}
                </label>
                <label>電話
                  <input id="doc-phone" name="phone" type="tel" value={form.phone} onInput={e => setForm("phone", e.currentTarget.value)} />
                  {alert("phone")}
                </label>
              </div>
            </article>

            <article class="mt-4">
              <h2>領収書</h2>
              <div class="grid">
                <label>但し書きの初期値
                  <input id="doc-receipt_note" name="receipt_note" value={form.receipt_note} onInput={e => setForm("receipt_note", e.currentTarget.value)} />
                  {alert("receipt_note")}
                </label>
                <label>敬称
                  <input id="doc-honorific" name="honorific" value={form.honorific} onInput={e => setForm("honorific", e.currentTarget.value)} />
                  {alert("honorific")}
                </label>
                <label>デザイン
                  <select id="doc-design" name="design" value={form.design} onChange={e => setForm("design", e.currentTarget.value as Design)}>
                    <option value="classic">クラシック</option>
                    <option value="japanese">和モダン</option>
                    <option value="contemporary">コンテンポラリー</option>
                  </select>
                  {alert("design")}
                </label>
                <label>番号の接頭辞（領収書）
                  <input id="doc-receipt_prefix" name="receipt_prefix" value={form.receipt_prefix} onInput={e => setForm("receipt_prefix", e.currentTarget.value)} />
                  {alert("receipt_prefix")}
                </label>
                <label>番号の接頭辞（宿泊証明書）
                  <input id="doc-certificate_prefix" name="certificate_prefix" value={form.certificate_prefix} onInput={e => setForm("certificate_prefix", e.currentTarget.value)} />
                  {alert("certificate_prefix")}
                </label>
              </div>
            </article>

            <article class="mt-4">
              <h2>適格請求書（インボイス）対応</h2>
              <div class="grid">
                <label class="wide flex items-center gap-2">
                  <input id="doc-invoice" type="checkbox" name="invoice" checked={form.invoice} onChange={e => setForm("invoice", e.currentTarget.checked)} />
                  適格請求書（インボイス）対応
                  {alert("invoice")}
                </label>
                <Show when={form.invoice}>
                  <label>登録番号
                    <input id="doc-registration_no" name="registration_no" value={form.registration_no} onInput={e => setForm("registration_no", e.currentTarget.value)} />
                    {alert("registration_no")}
                  </label>
                  <label>適用開始日（任意）
                    <input id="doc-registration_from" name="registration_from" type="date" value={form.registration_from} onInput={e => setForm("registration_from", e.currentTarget.value)} />
                    {alert("registration_from")}
                  </label>
                  <label>適用終了日（任意）
                    <input id="doc-registration_until" name="registration_until" type="date" value={form.registration_until} onInput={e => setForm("registration_until", e.currentTarget.value)} />
                    {alert("registration_until")}
                  </label>
                </Show>
                <div class="wide" id="doc-tax_categories">
                  <span class="text-xs font-medium text-stone-600">税区分</span>
                  <For each={form.tax_categories}>{(c, i) =>
                    <div class="mt-2 flex flex-wrap items-end gap-2">
                      <label class="flex-1">名前
                        <input id={`doc-tax_categories.${i()}.name`} value={c.name} onInput={e => setForm("tax_categories", i(), "name", e.currentTarget.value)} />
                        {alert(`tax_categories.${i()}.name`)}
                      </label>
                      <label>税率（%・空欄なら対象外）
                        <input id={`doc-tax_categories.${i()}.rate`} type="number" min="0" max="100" step="1" value={c.rate} onInput={e => setForm("tax_categories", i(), "rate", e.currentTarget.value)} />
                        {alert(`tax_categories.${i()}.rate`)}
                      </label>
                      <label class="flex items-center gap-1">
                        <input type="checkbox" checked={c.reduced} onChange={e => setForm("tax_categories", i(), "reduced", e.currentTarget.checked)} />
                        軽減税率
                      </label>
                      <button type="button" onClick={() => removeTax(i())}>削除</button>
                    </div>
                  }</For>
                  <button type="button" class="mt-2" onClick={addTax}>税区分を追加</button>
                  {alert("tax_categories")}
                </div>
                <label>端数処理
                  <select id="doc-rounding" name="rounding" value={form.rounding} onChange={e => setForm("rounding", e.currentTarget.value as Rounding)}>
                    <option value="floor">切り捨て</option>
                    <option value="round">四捨五入</option>
                    <option value="ceil">切り上げ</option>
                  </select>
                  {alert("rounding")}
                </label>
              </div>
            </article>

            <article class="mt-4">
              <h2>宿泊証明書</h2>
              <div class="grid">
                <label class="wide">証明文
                  <textarea id="doc-certificate_text" name="certificate_text" rows={4} value={form.certificate_text} onInput={e => setForm("certificate_text", e.currentTarget.value)} />
                  {alert("certificate_text")}
                </label>
              </div>
            </article>

            <article class="mt-4">
              <h2>権限</h2>
              <div class="grid">
                <label>発行できる人
                  <select id="doc-issue_role" name="issue_role" value={form.issue_role} onChange={e => setForm("issue_role", e.currentTarget.value as Role)}>
                    <option value="staff">受付スタッフ全員</option>
                    <option value="admin">管理者だけ</option>
                  </select>
                  {alert("issue_role")}
                </label>
                <label>失効できる人
                  <select id="doc-void_role" name="void_role" value={form.void_role} onChange={e => setForm("void_role", e.currentTarget.value as Role)}>
                    <option value="staff">受付スタッフ全員</option>
                    <option value="admin">管理者だけ</option>
                  </select>
                  {alert("void_role")}
                </label>
              </div>
            </article>

            <article class="mt-4">
              <h2>発行</h2>
              <div class="grid">
                <label class="wide flex items-center gap-2">
                  <input id="doc-enabled" type="checkbox" name="enabled" checked={form.enabled} onChange={e => setForm("enabled", e.currentTarget.checked)} />
                  この設定で正式に発行する
                </label>
                {alert("enabled")}
                <p class="wide text-xs text-stone-500">オフの間は見本だけ出せます。様式と税区分を経理が確認してからオンにしてください。</p>
                <p class="wide text-xs text-stone-500">保存すると次の発行から使われます。発行済みの帳票は変わりません。</p>
                <button class="btn-primary">保存する</button>
              </div>
            </article>
          </fieldset>
        </form>
      </Show>
    </>
  );
}
