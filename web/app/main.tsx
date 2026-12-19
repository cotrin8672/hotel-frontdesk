import { createEffect, createSignal, onCleanup, onMount, Show } from "solid-js";
import { render } from "solid-js/web";
import "./style.css";
import Drafts from "./Drafts";
import Account from "./Account";
import Rooms from "./Rooms";

type User = { login_id: string; role: "staff" | "admin"; must_change: boolean };

function App() {
  const [user, setUser] = createSignal<User>();
  const [page, setPage] = createSignal<"drafts" | "rooms" | "staff" | "password">("drafts");
  const tabs = new BroadcastChannel("frontdesk-session");
  const pendingLogout = "frontdesk:logout-pending";
  const expire = () => { setUser(undefined); setError("再度ログインしてください"); };
  tabs.onmessage = ({data}) => {
    if (!user() || (data.login === user()!.login_id && !data.mustChange)) return;
    setUser(undefined);
    setError("別のタブでログイン状態が変わりました");
  };
  onCleanup(() => tabs.close());
  createEffect(() => {
    if (!user()) return;
    let last = Date.now();
    const check = () => {
      if (Date.now() - last >= 15 * 60_000) void update("logout");
    };
    const touch = () => { check(); last = Date.now(); };
    const timer = setInterval(check, 1000);
    window.addEventListener("pointerdown", touch, true);
    window.addEventListener("keydown", touch, true);
    window.addEventListener("pageshow", check);
    document.addEventListener("visibilitychange", check);
    onCleanup(() => {
      clearInterval(timer);
      window.removeEventListener("pointerdown", touch, true);
      window.removeEventListener("keydown", touch, true);
      window.removeEventListener("pageshow", check);
      document.removeEventListener("visibilitychange", check);
    });
  });
  const [busy, setBusy] = createSignal(true);
  const [error, setError] = createSignal("");
  async function update(action?: "login" | "logout", body?: URLSearchParams) {
    setBusy(true);
    setError("");
    try {
      if (action) {
        if (action === "logout") {
          setUser(undefined);
          tabs.postMessage({lock: true});
          localStorage.setItem(pendingLogout, "1");
        }
        const res = await fetch(`/api/${action}`, { method: "POST", body, signal: AbortSignal.timeout(10000) });
        if (res.status === 401) return setError("IDまたはパスワードが違います");
        if (res.status === 429) return setError("少し待ってからお試しください");
        if (!res.ok) throw new Error();
        localStorage.removeItem(pendingLogout);
        if (action === "logout") return;
      }
      const me = await fetch("/api/me", { signal: AbortSignal.timeout(5000) });
      if (me.status === 401) setUser(undefined);
      else if (me.ok) {
        const staff: User = await me.json();
        if (localStorage.getItem(pendingLogout)) return;
        if (action === "login") tabs.postMessage({login: staff.login_id, mustChange: staff.must_change});
        setPage(staff.must_change ? "password" : "drafts");
        setUser(staff);
      }
      else throw new Error();
    } catch {
      setError(action === "logout" ? "画面はロック中です。ログアウトが完了していません。接続後に再読み込みしてください。"
        : "接続を確認できません。再読み込みして状態を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  onMount(() => void update(localStorage.getItem(pendingLogout) ? "logout" : undefined));
  return (
    <section classList={{ desk: !!user() }} aria-busy={busy()}>
      <Show when={user()} fallback={
        <>
        <h1>フロント受付</h1>
        <form method="post" onSubmit={(e) => {
          e.preventDefault();
          const { login_id, password } = e.currentTarget;
          void update("login", new URLSearchParams({ login_id: login_id.value, password: password.value }));
          password.value = "";
        }}>
          <label>スタッフID<input name="login_id" autocomplete="username" required /></label>
          <label>パスワード<input name="password" type="password" autocomplete="current-password" required /></label>
          <button disabled={busy()}>ログイン</button>
        </form>
        </>
      }>
        <header class="topbar">
        <h1>フロント受付</h1>
        <Show when={!user()!.must_change}>
          <nav aria-label="業務メニュー">
            <button aria-current={page() === "drafts"} onClick={() => setPage("drafts")}>予約</button>
            <button aria-current={page() === "rooms"} onClick={() => setPage("rooms")}>客室</button>
            <Show when={user()!.role === "admin"}><button aria-current={page() === "staff"} onClick={() => setPage("staff")}>スタッフ管理</button></Show>
            <button aria-current={page() === "password"} onClick={() => setPage("password")}>パスワード変更</button>
          </nav>
        </Show>
        <span class="operator">{user()!.login_id}</span>
        <button disabled={busy()} onClick={() => void update("logout")}>離席・ログアウト</button>
        </header>
        <Show when={page() === "rooms"}>
          <Rooms login={user()!.login_id} admin={user()!.role === "admin"} expired={expire} />
        </Show>
        <Show when={page() === "password" || page() === "staff"}>
          <Account login={user()!.login_id} staff={page() === "staff"} expired={expire}
            changed={() => { void update("logout"); setError("変更しました。新しいパスワードでログインしてください"); }} />
        </Show>
        <Show when={!user()!.must_change}>
          <div hidden={page() !== "drafts"}>
            <Drafts login={user()!.login_id} expired={expire} />
          </div>
        </Show>
      </Show>
      <Show when={error()}><p role="alert">{error()}</p></Show>
    </section>
  );
}

render(App, document.getElementById("app")!);
