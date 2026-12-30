// 无预览闸：真实总闸路径——public settings newYearEnabled=true 直接点亮。
import { chromium } from "playwright-core";
const browser = await chromium.launch({ executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" });
const ctx = await browser.newContext({ viewport: { width: 1680, height: 1050 }, deviceScaleFactor: 1.5 });
const page = await ctx.newPage();
await page.goto("http://localhost:48780/", { waitUntil: "domcontentloaded" });
await page.waitForTimeout(3000);
console.log("data-festival =", await page.evaluate(() => document.documentElement.dataset.festival));
console.log("lantern count =", await page.locator(".festival-lantern").count());
await page.screenshot({ path: "D:/ApexNexus/shots-festival/08-home-realpath.png" });
console.log("08 ok");
await browser.close();
