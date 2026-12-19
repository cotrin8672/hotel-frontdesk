import { createResource } from "solid-js";
import { render } from "solid-js/web";

function App() {
  const [status, { refetch }] = createResource(async () => {
    const response = await fetch("/api/health", { signal: AbortSignal.timeout(5000) });
    return response.status === 204 ? "接続済み" : "データベースに接続できません";
  });
  return (
    <>
      <h1>フロント受付</h1>
      <p role="status">
        {status.loading ? "接続確認中…" : status.error ? "サーバーに接続できません" : status()}
      </p>
      <button disabled={status.loading} onClick={() => void refetch()}>再確認</button>
    </>
  );
}

render(App, document.getElementById("app")!);
