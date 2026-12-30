import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { QueryClientProvider } from "@tanstack/react-query";
import { BrowserRouter } from "react-router-dom";
import { Toaster } from "sonner";

import App from "@/App";
import "@/i18n";
import { queryClient } from "@/lib/queryClient";
import { loadSiteSettings } from "@/lib/siteSettings";
import { applySiteSettings } from "@/store/preferences";
import "./index.css";
// 波 P131：新年主题装饰层（EVO 皮肤 + festival.newYear 总闸时生效）。
// 跟在 index.css 后面：同特异性下后加载者赢，节日色才盖得住 EVO 基底。
import "./festival.css";

/**
 * 波 P129：modulepreload 也掉沟里的兜底。vite 的 __vitePreload 在预载
 * （<link rel=modulepreload> 与路由级 import）失败时抛 vite:preloadError，
 * 走 lazy-page 那套额度记不到这里——单开一个 60 秒窗的 reload 闸，
 * 发版窗口里旧壳预载新 chunk 404 时自愈一次，真坏了不会循环刷。
 */
window.addEventListener("vite:preloadError", () => {
  const key = "apexnexus-preload-reloaded";
  // 波 P129.4：60 秒窗 + 窗内封顶两次。只靠窗口的话，index.html 真拿着
  // 已删 chunk 的旧壳时每分钟还会再刷一次——封顶后最多自愈两次就交给错误边界。
  let state = { count: 0, ts: 0 };
  try {
    state = JSON.parse(window.sessionStorage.getItem(key) ?? "null") ?? state;
  } catch {
    // 脏键当零次计。
  }
  if (Date.now() - state.ts > 60_000) state = { count: 0, ts: 0 };
  if (state.count >= 2) return;
  state.count += 1;
  state.ts = Date.now();
  window.sessionStorage.setItem(key, JSON.stringify(state));
  window.location.reload();
});

/**
 * 启动顺序：先拉站点设置 → 定皮肤 → 再渲染。
 *
 * 皮肤决定首屏的 <html data-skin>。如果先渲染再异步补站点设置，EVO 分站的用户会先看到
 * 一帧 apex 主题（侧栏、页脚、配色全是主站）再跳过去，也就是俗称的「闪一下」。
 * 代价是首屏多等一次 /api/public/settings（最多 2 秒；失败按空设置继续，见 lib/siteSettings.ts），
 * 换来的是一次渲染就是对的皮肤。
 * 回灌(2026-12-17)：93ca3e8 合并把这段 bootstrap 整块丢了，SKINS 收窄与默认主题
 * 落地全死——补回。
 */
async function bootstrap() {
  await loadSiteSettings();
  // 命中 EVO 域名且用户还没存过皮肤 → 这里把皮肤落成 evo（写 localStorage + <html data-skin>）；
  // 后台 lock=true 时则强制 evo 且不改本地存储，切换器里也只剩 evo。
  applySiteSettings();

  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <BrowserRouter>
          <App />
          <Toaster
            theme="dark"
            position="top-right"
            toastOptions={{
              style: {
                background: "#0b0d13",
                border: "1px solid #1d2230",
                color: "#e9edf6",
                fontSize: "12px",
              },
            }}
          />
        </BrowserRouter>
      </QueryClientProvider>
    </StrictMode>,
  );
}

void bootstrap();