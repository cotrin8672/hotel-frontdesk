import { createEffect, createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { render } from "solid-js/web";
import "./style.css";
import Drafts from "./Drafts";
import Account from "./Account";
import Rooms from "./Rooms";
import Today from "./Today";
import Settings from "./Settings";

type User = { login_id: string; role: "staff" | "admin"; must_change: boolean };
const iconPaths: Record<string, string> = {
  list: "M4 6h16M4 12h16M4 18h10",
  rooms: "M3 21V7l9-4 9 4v14M9 21v-6h6v6",
  plus: "M12 5v14M5 12h14",
  staff: "M16 21v-7M8 21v-7M12 3a4 4 0 1 1 0 8 4 4 0 0 1 0-8zM4 21v-2a4 4 0 0 1 4-4h8a4 4 0 0 1 4 4v2",
  key: "M15 7a4 4 0 1 1-1.2 7.8L7 21H3v-4l6.2-6.8A4 4 0 0 1 15 7z",
  yen: "M6 4l6 8 6-8M12 12v8M8 13h8M8 16h8",
  sun: "M12 8a4 4 0 1 1 0 8 4 4 0 0 1 0-8zM12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4",
};
function Icon(p: { name: string; class?: string }) {
  return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" class={p.class ?? "h-4 w-4"} aria-hidden="true"><path d={iconPaths[p.name]} /></svg>;
}
const todayLabel = () => new Intl.DateTimeFormat("ja-JP", { year: "numeric", month: "long", day: "numeric", weekday: "short", timeZone: "Asia/Tokyo" }).format(new Date());

function App() {
  const [user, setUser] = createSignal<User>();
  const [page, setPage] = createSignal<"today" | "drafts" | "rooms" | "settings" | "staff" | "password">("today");
  const tabs = new BroadcastChannel("frontdesk-session");
  const pendingLogout = "frontdesk:logout-pending";
  const expire = () => { setUser(undefined); setError("再度ログインしてください"); };
  tabs.onmessage = ({ data }) => {
    if (!user() || (data.login === user()!.login_id && !data.mustChange)) return;
    setUser(undefined);
    setError("別のタブでログイン状態が変わりました");
  };
  onCleanup(() => tabs.close());
  createEffect(() => {
    if (!user()) return;
    let last = Date.now();
    const check = () => { if (Date.now() - last >= 15 * 60_000) void update("logout"); };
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
          tabs.postMessage({ lock: true });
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
        if (action === "login") tabs.postMessage({ login: staff.login_id, mustChange: staff.must_change });
        setPage(staff.must_change ? "password" : "today");
        setUser(staff);
      } else throw new Error();
    } catch {
      setError(action === "logout" ? "画面はロック中です。ログアウトが完了していません。接続後に再読み込みしてください。"
        : "接続を確認できません。再読み込みして状態を確認してください。");
    } finally {
      setBusy(false);
    }
  }
  onMount(() => void update(localStorage.getItem(pendingLogout) ? "logout" : undefined));
  const locked = () => !!user()?.must_change;
  const navItems = () => locked() ? [{ key: "password" as const, label: "パスワード変更", icon: "key" }] : [
    { key: "today" as const, label: "今日", icon: "sun" },
    { key: "drafts" as const, label: "予約", icon: "list" },
    { key: "rooms" as const, label: "客室", icon: "rooms" },
    ...(user()?.role === "admin" ? [{ key: "settings" as const, label: "料金・帳票設定", icon: "yen" }, { key: "staff" as const, label: "スタッフ管理", icon: "staff" }] : []),
    { key: "password" as const, label: "パスワード変更", icon: "key" },
  ];
  const newReservation = () => {
    if (locked()) return;
    if (window.dispatchEvent(new CustomEvent("frontdesk:new", { cancelable: true }))) setPage("drafts");
  };
  return (
    <Show when={user()} fallback={
      <div class="flex min-h-screen items-center justify-center bg-stone-50 px-4">
        <div class="w-full max-w-sm rounded-2xl border border-stone-200 bg-white p-8 shadow-sm">
          <p class="text-xs font-medium tracking-wide text-teal-700">フロント業務</p>
          <h1 class="mt-1 mb-6 text-xl font-bold">フロント受付</h1>
          <form method="post" onSubmit={(e) => {
            e.preventDefault();
            const { login_id, password } = e.currentTarget;
            void update("login", new URLSearchParams({ login_id: login_id.value, password: password.value }));
            password.value = "";
          }}>
            <label class="label">スタッフID<input class="field" name="login_id" autocomplete="username" required /></label>
            <label class="label mt-3">パスワード<input class="field" name="password" type="password" autocomplete="current-password" required /></label>
            <button class="btn-primary mt-5 w-full" disabled={busy()}>ログイン</button>
          </form>
          <Show when={error()}><p class="mt-4 text-sm text-rose-700" role="alert">{error()}</p></Show>
        </div>
      </div>
    }>
      <div class="min-h-screen bg-stone-50 md:flex" aria-busy={busy()}>
        <aside class="sticky top-0 hidden h-screen w-48 shrink-0 flex-col border-r border-stone-200 bg-white px-3 py-4 md:flex">
          <div class="mb-5 px-2">
            <p class="text-sm font-bold">フロント受付</p>
            <p class="text-xs text-stone-500">予約・客室管理</p>
          </div>
          <button class="btn-primary mb-4 justify-start py-2" disabled={locked()} onClick={newReservation}>
            <Icon name="plus" />新規予約
          </button>
          <nav class="space-y-0.5" aria-label="メインメニュー">
            <For each={navItems()}>{item =>
              <button aria-current={page() === item.key ? "page" : undefined} onClick={() => setPage(item.key)}
                class="flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left text-sm"
                classList={{ "bg-stone-100 font-medium text-stone-900": page() === item.key, "text-stone-500 hover:bg-stone-50 hover:text-stone-800": page() !== item.key }}>
                <Icon name={item.icon} />{item.label}
              </button>
            }</For>
          </nav>
          <div class="mt-auto space-y-3">
            <p class="rounded-lg bg-teal-50 p-2.5 text-[11px] leading-relaxed text-teal-900">館内の予約管理画面です。入力内容は保存されるまで確定しません。</p>
            <div class="flex items-center justify-between gap-2 border-t border-stone-100 px-2 pt-3">
              <span class="min-w-0 truncate text-xs text-stone-600">{user()!.login_id}</span>
              <button class="btn-ghost shrink-0 whitespace-nowrap px-2 py-1 text-xs" disabled={busy()} onClick={() => void update("logout")}>ログアウト</button>
            </div>
          </div>
        </aside>
        <div class="min-w-0 flex-1">
          <header class="sticky top-0 z-20 flex items-center gap-3 border-b border-stone-200 bg-stone-50/90 px-4 py-3 backdrop-blur md:px-8">
            <span class="text-sm font-bold md:hidden">フロント受付</span>
            <nav class="flex gap-1 overflow-x-auto md:hidden" aria-label="メインメニュー">
              <For each={navItems()}>{item =>
                <button aria-current={page() === item.key ? "page" : undefined} onClick={() => setPage(item.key)}
                  class="rounded-lg px-2 py-1 text-xs whitespace-nowrap" classList={{ "bg-stone-200 font-medium": page() === item.key, "text-stone-600": page() !== item.key }}>{item.label}</button>
              }</For>
            </nav>
            <p class="ml-auto text-xs text-stone-500 tabular-nums md:text-sm">{todayLabel()}</p>
            <button class="btn md:hidden px-2 py-1 text-xs" disabled={busy()} onClick={() => void update("logout")}>ログアウト</button>
          </header>
          <main class="px-4 py-5 md:px-8 md:py-6" classList={{ desk: page() !== "today" }}>
            <Show when={page() === "rooms"}>
              <Rooms login={user()!.login_id} admin={user()!.role === "admin"} expired={expire} />
            </Show>
            <Show when={page() === "settings"}>
              <Settings login={user()!.login_id} expired={expire} />
            </Show>
            <Show when={page() === "password" || page() === "staff"}>
              <Account login={user()!.login_id} staff={page() === "staff"} expired={expire}
                changed={() => { void update("logout"); setError("変更しました。新しいパスワードでログインしてください"); }} />
            </Show>
            <Show when={page() === "today"}>
              <Today login={user()!.login_id} expired={expire} open={(id) => { if (window.dispatchEvent(new CustomEvent("frontdesk:open", { detail: id, cancelable: true }))) setPage("drafts"); }} />
            </Show>
            <Show when={!user()!.must_change}>
              <div hidden={page() !== "drafts"}>
                <Drafts login={user()!.login_id} expired={expire} />
              </div>
            </Show>
            <Show when={error()}><p class="mt-4 rounded-lg bg-amber-50 p-3 text-sm text-amber-900" role="alert">{error()}</p></Show>
          </main>
        </div>
      </div>
    </Show>
  );
}

render(App, document.getElementById("app")!);
