// 48773 容器栈实锤：前台真闸点亮 + 后台面板可见。
import { chromium } from "playwright-core";
const browser = await chromium.launch({ executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" });
const ctx = await browser.newContext({ viewport: { width: 1680, height: 1050 }, deviceScaleFactor: 1.5 });
const page = await ctx.newPage();

// 前台：无预览闸，纯靠容器 API 的 newYearEnabled
await page.goto("http://127.0.0.1:48773/", { waitUntil: "domcontentloaded" });
await page.waitForTimeout(3200);
console.log("home data-festival =", await page.evaluate(() => document.documentElement.dataset.festival));
console.log("lanterns =", await page.locator(".festival-lantern").count());
await page.screenshot({ path: "D:/ApexNexus/shots-festival/11-48773-home.png" });

// 后台：登录 123/123 → /admin/design → 滚到底
await page.goto("http://127.0.0.1:48773/login");
await page.waitForTimeout(1200);
const form = page.locator("form").first();
await form.locator('input:not([type="password"])').first().fill("123");
await form.locator('input[type="password"]').first().fill("123");
await form.locator('button[type="submit"]').first().click();
await page.waitForURL(/admin|\/$/, { timeout: 20000 }).catch(() => {});
console.log("after login:", page.url());
await page.goto("http://127.0.0.1:48773/admin/design");
await page.waitForTimeout(1200);
await page.waitForTimeout(900);
await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
await page.waitForTimeout(700);
const panelCount = await page.locator("text=新年主题 · 丁未羊年").count();
console.log("panel found =", panelCount);
await page.screenshot({ path: "D:/ApexNexus/shots-festival/12-48773-admin.png" });
console.log("done");
await browser.close();
