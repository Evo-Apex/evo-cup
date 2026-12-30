// 收尾：后台面板底 + 杯赛页让位。
import { chromium } from "playwright-core";
const browser = await chromium.launch({ executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" });
const ctx = await browser.newContext({ viewport: { width: 1680, height: 1050 }, deviceScaleFactor: 1.5 });
const page = await ctx.newPage();

// 后台面板（登录态复用：直接走 API 拿 token 塞 localStorage）
const login = await (await fetch("http://127.0.0.1:48881/api/auth/login", {
  method: "POST", headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ login: "123", password: "IVz0C3LrfEWeyuOu" }),
})).json();
const token = login?.data?.token;
await page.addInitScript((t) => {
  for (const k of Object.keys(localStorage)) if (k.includes("token") || k.includes("auth")) localStorage.removeItem(k);
  localStorage.setItem("apexnexus.token", t);
  localStorage.setItem("token", t);
}, token);
await page.goto("http://localhost:48780/admin/design");
await page.waitForLoadState("networkidle");
const panel = page.locator("text=新年主题 · 丁未羊年").first();
await panel.scrollIntoViewIfNeeded().catch(() => {});
await page.evaluate(() => window.scrollBy(0, 240));
await page.waitForTimeout(600);
await page.screenshot({ path: "D:/ApexNexus/shots-festival/09-admin-panel-bottom.png" });
console.log("09 ok");

// 杯赛页：整层让位——lantern 0、topline 0、nav badge 0
await page.goto("http://localhost:48780/worlds-edge-cup");
await page.waitForLoadState("networkidle");
await page.waitForTimeout(1500);
const counts = await page.evaluate(() => ({
  festival: document.documentElement.dataset.festival || null,
  lanterns: document.querySelectorAll(".festival-lantern").length,
  topline: document.querySelectorAll(".festival-topline").length,
  badge: document.querySelectorAll(".festival-nav-badge").length,
  decor: document.querySelectorAll(".festival-decor").length,
}));
console.log("cup page:", JSON.stringify(counts));
await page.screenshot({ path: "D:/ApexNexus/shots-festival/10-cup-page.png" });
console.log("10 ok");

// 首页对照
await page.goto("http://localhost:48780/");
await page.waitForTimeout(2500);
const home = await page.evaluate(() => ({
  lanterns: document.querySelectorAll(".festival-lantern").length,
  topline: document.querySelectorAll(".festival-topline").length,
  badge: document.querySelectorAll(".festival-nav-badge").length,
}));
console.log("home:", JSON.stringify(home));
await browser.close();
