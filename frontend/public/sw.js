/**
 * 服务工智能体 · 自毁清理版（波 P135.2）。
 *
 * 背景：容器/部署历史里某代构建可能注册过 service worker（vite-plugin-pwa 时代的
 * registerSW.js + sw.js）。SPA fallback 让 /sw.js 的 404 变成 200 + index.html，
 * Chrome 的更新检查拿到 HTML 解析失败 → 更新报错 → 旧注册带着 precache 永远活着，
 * 每次导航都喂旧 index.html——用户端看不到新素材就是这么来的。
 *
 * 这个文件的作用：只要浏览器里还有旧注册，更新检查就会拿到这份**真 JS**（字节
 * 不同 → 触发更新 → 安装 → activate 里注销自己 + 删光所有 Cache Storage）。
 * 没有旧注册时它永远不被 fetch，纯死文件。
 */

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      // 删光所有 Cache Storage（precache / runtime 全清）。
      const keys = await caches.keys();
      await Promise.all(keys.map((k) => caches.delete(k)));
      // 注销自己（连 scope 里所有注册）。
      const reg = await self.registration;
      await reg.unregister();
      // 把还开着的 client 认领回来，刷新一次拿真身。
      const clients = await self.clients.claim();
      const all = await self.clients.matchAll();
      for (const c of all) c.navigate(c.url);
    })(),
  );
});