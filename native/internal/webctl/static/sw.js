const CACHE_NAME = "sumika-pwa-shell-v2";
const OFFLINE_HTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Sumika 未启动</title>
  <style>
    body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #111215; color: #e5e7eb; font-family: "Sarasa UI SC", system-ui, sans-serif; }
    .card { max-width: 420px; padding: 24px; border-radius: 14px; background: #181a1f; border: 1px solid rgba(255,255,255,0.08); }
    h1 { margin: 0 0 8px; font-size: 16px; }
    p { margin: 0 0 16px; font-size: 13px; color: #9ca3af; line-height: 1.6; }
    button { background: #38bdf8; color: #0b1016; border: 0; border-radius: 999px; padding: 8px 16px; font-weight: 600; cursor: pointer; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Sumika 后台未运行</h1>
    <p>当前无法连接到本地 Sumika 服务。请先启动 Sumika 桌面程序，再点击下方重试。</p>
    <button onclick="location.reload()">重新连接</button>
  </div>
</body>
</html>`;

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k)))
    ).then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.pathname.startsWith("/api/")) return;
  if (req.mode === "navigate") {
    event.respondWith(
      fetch(req).catch(() =>
        new Response(OFFLINE_HTML, {
          status: 503,
          headers: { "Content-Type": "text/html; charset=utf-8" },
        })
      )
    );
  }
});
