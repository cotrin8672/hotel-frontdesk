import { createEffect, createSignal, For, Show } from "solid-js";

type Staff = { login_id: string; role: string; active: boolean; must_change: boolean };

export default function Account(p: { login: string; staff: boolean; expired(): void; changed(): void }) {
  const [rows, setRows] = createSignal<Staff[]>([]);
  const [busy, setBusy] = createSignal(false);
  const [notice, setNotice] = createSignal("");
  const [temporary, setTemporary] = createSignal("");

  async function request(action = "", values?: URLSearchParams) {
    setBusy(true);
    setNotice("");
    setTemporary("");
    const headers = { "X-Staff-ID": p.login };
    try {
      if (action) {
        const res = await fetch(action === "password" ? "/api/password" : `/api/staff/${action}`, {
          headers, method: "POST", body: values, signal: AbortSignal.timeout(10000),
        });
        if (res.status === 401) return p.expired();
        if (res.status === 429) return setNotice("少し待ってからお試しください");
        if (res.status === 409) return setNotice("IDの重複または状態の変更があります。一覧を再確認してください");
        if (res.status === 422) return setNotice("入力内容を確認してください。現在と同じパスワードは使えません");
        if (!res.ok) throw new Error();
        if (action === "password") return p.changed();
        if (res.status === 200) setTemporary(`${values!.get("login_id")} の仮パスワード：${(await res.json()).temporary}`);
      }
      const res = await fetch("/api/staff", { headers, signal: AbortSignal.timeout(5000) });
      if (res.status === 401) return p.expired();
      if (!res.ok) throw new Error();
      setRows(await res.json());
    } catch {
      setNotice("処理結果を確認できません。再読み込みして状態を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  createEffect(() => {
    setNotice("");
    setTemporary("");
    if (p.staff) void request();
  });
  function submit(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
    e.preventDefault();
    const values = new URLSearchParams();
    new FormData(e.currentTarget).forEach((value, key) => values.set(key, String(value)));
    if (!p.staff && values.get("new_password") !== values.get("confirm")) {
      setNotice("新しいパスワードが一致しません");
      return;
    }
    values.delete("confirm");
    void request(p.staff ? "create" : "password", values);
    e.currentTarget.reset();
  }
  return (
    <fieldset disabled={busy()}>
      <Show when={notice()}><p role="alert">{notice()}</p></Show>
      <Show when={p.staff} fallback={
        <form method="post" onSubmit={submit}>
          <h2>パスワード変更</h2>
          <p>仮パスワードの場合は変更してから予約を開けます。変更後は再ログインが必要です。</p>
          <label>現在のパスワード<input type="password" autocomplete="current-password" required name="current_password" /></label>
          <label>新しいパスワード（15文字以上）<input type="password" autocomplete="new-password" required minlength={15} name="new_password" /></label>
          <label>確認入力<input type="password" autocomplete="new-password" required name="confirm" /></label>
          <button class="btn-primary">変更してログアウト</button>
        </form>
      }>
        <h2>スタッフ管理</h2>
        <form method="post" onSubmit={submit} class="grid">
          <label>スタッフID<input name="login_id" pattern="[a-zA-Z0-9_.\-]{1,64}" required autocomplete="off" /></label>
          <label>権限<select name="role"><option value="staff">受付</option><option value="admin">管理者</option></select></label>
          <button class="btn-primary">スタッフを追加</button>
        </form>
        <Show when={temporary()}><p role="status">{temporary()}<button onClick={() => setTemporary("")}>閉じる（再表示できません）</button></p></Show>
        <For each={rows()}>{row => {
          const act = (action: string, label: string) =>
            <button onClick={() => {
              if (confirm(`${row.login_id}：${label}しますか？`)) void request(action, new URLSearchParams({ login_id: row.login_id }));
            }}>{label}</button>;
          return <header class="staff">
            <strong>{row.login_id}</strong>
            <span>{row.role === "admin" ? "管理者" : "受付"} · {!row.active ? "無効" : row.must_change ? "初回変更待ち" : "有効"}</span>
            <Show when={row.login_id !== p.login}>
              <Show when={row.active}>{act("reset", "仮パスワード再発行")}</Show>
              {row.active ? act("disable", "無効化") : act("enable", "有効化")}
            </Show>
          </header>;
        }}</For>
      </Show>
    </fieldset>
  );
}
