// 波 P93 chunkLoader 单测 + 波 P129 按 chunk 计额改写。
// 覆盖：成功直通 / 首次失败记额+reload / 同 chunk 第二次失败仍 reload /
// 额度用完直接抛 / 90 秒窗过期重新给额 / 无 window 不炸 / 键名契约。
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CHUNK_RELOAD_KEY, chunkLoader } from "./lazy-page";

type FakeWin = {
  sessionStorage: {
    getItem: (k: string) => string | null;
    setItem: (k: string, v: string) => void;
  };
  location: { reload: () => void };
};

function stubWindow(initial?: Record<string, string>): FakeWin {
  const store = new Map(Object.entries(initial ?? {}));
  const win: FakeWin = {
    sessionStorage: {
      getItem: (k) => store.get(k) ?? null,
      setItem: (k, v) => void store.set(k, v),
    },
    location: { reload: vi.fn() },
  };
  (globalThis as { window?: unknown }).window = win;
  return win;
}

const originalWindow = (globalThis as { window?: unknown }).window;

beforeEach(() => {
  delete (globalThis as { window?: unknown }).window;
  vi.restoreAllMocks();
});
afterEach(() => {
  if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
  else (globalThis as { window?: unknown }).window = originalWindow;
});

const URL_ERROR = "Failed to fetch dynamically imported module: https://evo.apexcup.xyz/static/Applications-Bsr5XMRm.js";
const KEY = `${CHUNK_RELOAD_KEY}:Applications-Bsr5XMRm.js`;

describe("chunkLoader 成功直通", () => {
  it("loader 正常时原样透出模块", async () => {
    const mod = { default: () => null };
    const load = chunkLoader(() => Promise.resolve(mod));
    await expect(load()).resolves.toBe(mod);
  });
});

describe("chunk 404 首次失败", () => {
  it("按文件名记额 + 整页 reload + 抛原错误", async () => {
    const win = stubWindow();
    const boom = new Error(URL_ERROR);
    const load = chunkLoader(() => Promise.reject(boom));
    await expect(load()).rejects.toBe(boom);
    expect(win.sessionStorage.getItem(KEY)).toContain('"count":1');
    expect(win.location.reload).toHaveBeenCalledTimes(1);
  });
});

describe("同 chunk 连续失败", () => {
  it("第二次失败仍 reload（额度 2）", async () => {
    const win = stubWindow({ [KEY]: JSON.stringify({ count: 1, ts: Date.now() }) });
    const boom = new Error(URL_ERROR);
    const load = chunkLoader(() => Promise.reject(boom));
    await expect(load()).rejects.toBe(boom);
    expect(win.sessionStorage.getItem(KEY)).toContain('"count":2');
    expect(win.location.reload).toHaveBeenCalledTimes(1);
  });

  it("额度用完直接抛，不再 reload", async () => {
    const win = stubWindow({ [KEY]: JSON.stringify({ count: 2, ts: Date.now() }) });
    const boom = new Error(URL_ERROR);
    const load = chunkLoader(() => Promise.reject(boom));
    await expect(load()).rejects.toBe(boom);
    expect(win.location.reload).not.toHaveBeenCalled();
  });

  it("90 秒窗过期后重新给额", async () => {
    const now = vi.spyOn(Date, "now").mockReturnValue(1_000_000);
    const win = stubWindow({ [KEY]: JSON.stringify({ count: 2, ts: 1_000_000 - 91_000 }) });
    const boom = new Error(URL_ERROR);
    const load = chunkLoader(() => Promise.reject(boom));
    await expect(load()).rejects.toBe(boom);
    expect(win.sessionStorage.getItem(KEY)).toContain('"count":1');
    expect(win.location.reload).toHaveBeenCalledTimes(1);
    now.mockRestore();
  });

  it("不同 chunk 互不占额", async () => {
    const win = stubWindow({ [KEY]: JSON.stringify({ count: 2, ts: Date.now() }) });
    const boom = new Error("Failed to fetch dynamically imported module: https://x/static/Index-Other123.js");
    const load = chunkLoader(() => Promise.reject(boom));
    await expect(load()).rejects.toBe(boom);
    expect(win.location.reload).toHaveBeenCalledTimes(1);
  });
});

describe("无 window（SSR / node）", () => {
  it("失败直接抛，不碰 sessionStorage 也不炸", async () => {
    const boom = new Error("chunk gone");
    const load = chunkLoader(() => Promise.reject(boom));
    await expect(load()).rejects.toBe(boom);
  });
});

describe("键名契约", () => {
  it("CHUNK_RELOAD_KEY 是 apexnexus-chunk-reloaded", () => {
    expect(CHUNK_RELOAD_KEY).toBe("apexnexus-chunk-reloaded");
  });
});