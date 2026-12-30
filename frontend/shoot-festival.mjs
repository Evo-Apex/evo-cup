// 波 P131 新年主题目检：预览闸强制开启 → 幕布 / 首页 / 页脚 / 后台设计设置四张图。
import { chromium } from "playwright-core";
import fs from "node:fs";

const OUT = "D:/ApexNexus/shots-festival";
fs.mkdirSync(OUT, { recursive: true });

const browser = await chromium.launch({
  executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe",
});

// ---- 前台（预览闸开）----
const ctx = await browser.newContext({ viewport: { width: 1680, height: 1050 }, deviceScaleFactor: 1.5 });
await ctx.addInitScript(() => {
  localStorage.setItem("apexnexus.festivalPreview", "true");
  // 幕布只在会话第一次播：拍完幕布那张后清掉，避免影响后续？不——session 每 page 独立，
  // 这里统一让幕布播，第一张 700ms 拍幕布，之后等它淡出。
});
const page = await ctx.newPage();
await page.goto("http://localhost:48780/", { waitUntil: "domcontentloaded" });
await page.waitForTimeout(650);
await page.screenshot({ path: `${OUT}/01-curtain.png` });
console.log("01 curtain ok, data-festival =", await page.evaluate(() => document.documentElement.dataset.festival));

await page.waitForTimeout(2400); // 幕布淡出 + 首页数据落地
await page.screenshot({ path: `${OUT}/02-home-top.png` });
console.log("02 home ok");

// 页脚：滚到底
await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
await page.waitForTimeout(900);
await page.screenshot({ path: `${OUT}/03-footer.png` });
console.log("03 footer ok");

// 杯赛页让位验证（如果入口可见）
await page.evaluate(() => window.scrollTo(0, 0));
const cupHref = await page.evaluate(() => {
  const link = [...document.querySelectorAll('header a[href], nav a[href]')].find((a) => (a.getAttribute("href") || "").includes("cup") || (a.textContent || "").includes("世界尽头"));
  return link ? link.getAttribute("href") : null;
});
console.log("cup href:", cupHref);

// 移动端窄屏：右灯笼单挂 + 首屏图让位
const mob = await ctx.newPage();
await mob.setViewportSize({ width: 480, height: 900 });
await mob.goto("http://localhost:48780/", { waitUntil: "domcontentloaded" });
await mob.waitForTimeout(2800);
await mob.screenshot({ path: `${OUT}/04-mobile.png` });
console.log("04 mobile ok");

// ---- 后台设计设置（登录 owner）----
const actx = await browser.newContext({ viewport: { width: 1680, height: 1050 }, deviceScaleFactor: 1.5 });
const apage = await actx.newPage();
await apage.goto("http://localhost:48780/login");
await apage.locator('input:not([type="password"])').first().fill("owner");
await apage.locator('input[type="password"]').first().fill("IVz0C3LrfEWeyuOu");
await apage.locator('button[type="submit"]').first().click();
await apage.waitForURL(/admin/, { timeout: 15000 }).catch(() => {});
await apage.goto("http://localhost:48780/admin/design");
await apage.waitForLoadState("networkidle");
await apage.waitForTimeout(800);
await apage.screenshot({ path: `${OUT}/05-admin-design-top.png` });
console.log("05 admin top ok");
// 滚到新年面板
const panel = apage.locator("text=新年主题 · 丁未羊年").first();
await panel.scrollIntoViewIfNeeded().catch(() => {});
await apage.waitForTimeout(500);
await apage.screenshot({ path: `${OUT}/06-admin-newyear-panel.png` });
console.log("06 admin panel ok");

await browser.close();
console.log("done");