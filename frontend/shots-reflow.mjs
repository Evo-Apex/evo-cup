// shots-reflow.mjs —— 波 P139 删队重排后台验收截图：
// 选场 + 传八张表 + 删队勾选 → 预览核对 → 逐局核对展开 → 版本表。
import { mkdirSync } from "node:fs";
import { chromium } from "playwright-core";

const BASE = "http://localhost:48773";
const API = "http://localhost:48880";
const DIR = "D:/ApexNexus/backend/internal/service/testdata/reflow23727";
const TID = "57530201-15fc-420d-ad87-1f4707d47bd1";
const OUT = new URL("../shots-reflow/", import.meta.url).pathname.replace(/^\/([A-Z]:)/, "$1");
mkdirSync(OUT, { recursive: true });

const browser = await chromium.launch({
  executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe",
  headless: true,
});
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: "zh-CN" });
const page = await ctx.newPage();
const login = await fetch(`${API}/api/auth/login`, {
  method: "POST", headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ login: "123", password: "123" }),
}).then((r) => r.json());
const token = login.data?.token ?? login.token;
const me = await fetch(`${API}/api/auth/me`, { headers: { Authorization: `Bearer ${token}` } }).then((r) => r.json());
await page.goto(`${BASE}/`);
await page.evaluate(([t, u]) => localStorage.setItem("apexnexus.auth", JSON.stringify({ token: t, user: u })), [token, me.data ?? me.user ?? me]);

async function shot(name) {
  await page.screenshot({ path: OUT + name });
  console.log("shot", name);
}
async function safe(label, fn) {
  try { await fn(); } catch (e) { console.log("!!", label, "-", String(e.message ?? e).split("\n")[0]); }
}

await page.goto(`${BASE}/admin/elo`, { waitUntil: "domcontentloaded" });
await page.waitForTimeout(2500);
await safe("dismiss", () => page.keyboard.press("Escape"));
await safe("tab", () => page.locator("button:visible", { hasText: "删队重排" }).first().click({ force: true }));
await page.waitForTimeout(800);

// 选比赛 + 传文件 + 删队。
await safe("tournament", () => page.locator("#reflow-target").selectOption(TID));
await page.waitForTimeout(500);
const csvs = [1, 2, 3, 4, 5, 6].map((n) => `${DIR}/csv/23727_${n}.csv`);
csvs.push(`${DIR}/csv/23727_overall.csv`, `${DIR}/csv/23727_overall (1).csv`);
await safe("files", () => page.locator("#reflow-files").setInputFiles(csvs));
await page.waitForTimeout(800);
// 删队勾一个（P20 已删完的表，勾着演示用途——预览会报缺队？不：P20 不在表里，勾它无效名。
// 表里勾一支演示：不勾，纯看预览核对表。
await shot("01-reflow-panel.png");

await safe("preview", () => page.locator("button:visible", { hasText: "预览核对" }).first().click({ force: true }));
await page.waitForTimeout(4000);
await safe("scroll", () => page.locator("text=核对：").first().scrollIntoViewIfNeeded({ timeout: 5000 }));
await shot("02-reflow-preview.png");

await safe("audit", () => page.locator("button:visible", { hasText: "展开逐局核对" }).first().click({ force: true }));
await page.waitForTimeout(800);
await shot("03-reflow-audit.png");

// 版本表（回滚过的那版应在）。
await safe("scroll versions", () => page.locator("text=版本").first().scrollIntoViewIfNeeded({ timeout: 4000 }));
await page.waitForTimeout(400);
await shot("04-reflow-versions.png");

await browser.close();
console.log("done →", OUT);