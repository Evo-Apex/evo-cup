import { lazy, type ComponentType } from "react";

/**
 * 代码分割页组件：懒加载 + chunk 失败自愈重载。
 *
 * 为什么统一一个工具：vite 每次发版都换 hash，用户挂在旧页面上点导航
 * 拉到 404 chunk 是常态——失败时整页 reload 拿到新 index.html 就自愈。
 *
 * 波 P129 收紧口径：旧实现是全局一个 sessionStorage 标记，整个 tab 只许
 * 自愈一次。发版窗口里第一次 reload 撞上边缘缓存的旧壳（或正在替换文件），
 * 标记就永久落下了——同一个 tab 之后每次进页都直接抛给错误边界，
 * 「无限刷新都加载失败」就是这么来的。改成按 chunk 文件名计数：
 * 同一个 chunk 一个 tab 最多自愈两次，两次之间隔 90 秒以上重新给机会；
 * 不同 chunk 的失败互不占用额度。
 *
 * App.tsx 的 AdminApp 壳与各后台子页共用这一份。
 * 波 P93：catch 逻辑提取成 chunkLoader（可单测——node 环境 stub window），
 * lazyPage 只是它的 lazy() 包装。
 */
export const CHUNK_RELOAD_KEY = "apexnexus-chunk-reloaded";
const CHUNK_RETRY_LIMIT = 2;
const CHUNK_RETRY_WINDOW_MS = 90_000;

type ChunkRetryState = { count: number; ts: number };

/** 错误消息里抠 chunk 文件名：Failed to fetch dynamically imported module: https://…/Applications-Bsr5XMRm.js */
function chunkNameFromError(err: unknown): string {
  const match = String((err as Error)?.message ?? err).match(/\/static\/([\w.-]+\.js)/);
  return match ? match[1] : "unknown";
}

function canReloadChunk(key: string): boolean {
  if (typeof window === "undefined") return false;
  let state: ChunkRetryState = { count: 0, ts: 0 };
  try {
    const raw = window.sessionStorage.getItem(key);
    if (raw) state = JSON.parse(raw) as ChunkRetryState;
  } catch {
    // 脏键当零次计。
  }
  if (state.count > 0 && Date.now() - state.ts > CHUNK_RETRY_WINDOW_MS) state = { count: 0, ts: 0 };
  if (state.count >= CHUNK_RETRY_LIMIT) return false;
  state.count += 1;
  state.ts = Date.now();
  try {
    window.sessionStorage.setItem(key, JSON.stringify(state));
  } catch {
    // 隐私模式写不进去也照样 reload。
  }
  return true;
}

/**
 * 包一层「失败自愈」：chunk 404 时按文件名记一次额度再整页 reload，
 * 额度用完还失败说明真坏了，直接抛给 Suspense 边界。
 */
export function chunkLoader(loader: () => Promise<{ default: ComponentType<any> }>) {
  return () =>
    loader().catch((err: unknown) => {
      const key = `${CHUNK_RELOAD_KEY}:${chunkNameFromError(err)}`;
      if (canReloadChunk(key)) window.location.reload();
      throw err;
    });
}

export function lazyPage(loader: () => Promise<{ default: ComponentType<any> }>) {
  return lazy(chunkLoader(loader));
}