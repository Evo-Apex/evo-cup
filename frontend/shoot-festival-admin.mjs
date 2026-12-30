// 波 P131 目检（admin 段重拍）：form 作用域收窄，登录失败直接报 URL。
import { chromium } from "playwright-core";
import fs from "node:fs";

const OUT = "D:/ApexNexus/shots-festival";
fs.mkdirSync(OUT, { recursive: true });

const browser = await chromium.launch({
  executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe",
});
const ctx = await browser.newContext({ viewport: { width: 1680, height: 1050 }, deviceScaleFactor: 1.5 });
const page = await ctx.newPage();

await page.goto("http://localhost:48780/login");
await page.waitForLoadState("networkidle");
const form = page.locator("form").first();
await form.locator('input:not([type="password"])').first().fill("123");
await form.locator('input[type="password"]').first().fill("IVz0C3LrfEWeyuOu");
await form.locator('button[type="submit"]').first().click();
await page.waitForURL(/admin/, { timeout: 20000 }).catch(() => {});
console.log("after login:", page.url());

await page.goto("http://localhost:48780/admin/design");
await page.waitForLoadState("networkidle");
await page.waitForTimeout(900);
await page.screenshot({ path: `${OUT}/05-admin-design-top.png` });
console.log("05 ok");

const panel = page.locator("text=新年主题 · 丁未羊年").first();
await panel.scrollIntoViewIfNeeded().catch(() => {});
await page.waitForTimeout(500);
await page.screenshot({ path: `${OUT}/06-admin-newyear-panel.png` });
console.log("06 ok");

// 顺手点一下开关 + 保存，验证 PATCH 通路（回包 newYearEnabled 应为 true）
await form.locator("body").click({ position: { x: 5, y: 5 } }).catch(() => {});
const toggle = page.locator('label:has-text("显示新年主题") input[type="checkbox"]').first();
await toggle.scrollIntoViewIfNeeded();
const before = await toggle.isChecked();
await toggle.setChecked(!before);
await page.locator('button:has-text("保存")').first().click();
await page.waitForTimeout(1500);
await page.screenshot({ path: `${OUT}/07-admin-saved.png` });
console.log("07 ok, toggled", before, "->", !before);

// 看公开设置回包
const settings = await page.evaluate(async () => (await fetch("/api/public/settings")).json());
console.log("public settings:", JSON.stringify(settings).slice(0, 300));

await browser.close();
console.log("done");