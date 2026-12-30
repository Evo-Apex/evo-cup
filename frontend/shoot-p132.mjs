// P133 验收 v5：getAnimations() 冻结幕布 + 烟花探针 + 页脚 + 窄屏。
import { chromium } from "playwright-core";
const OUT = "D:/ApexNexus/shots-festival";
const browser = await chromium.launch({ executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" });
const ctx = await browser.newContext({ viewport: { width: 1600, height: 950 }, deviceScaleFactor: 1 });
await ctx.addInitScript(() => { try { sessionStorage.removeItem("apexnexus.curtain.shown"); } catch {} });
const page = await ctx.newPage();

// 1) 幕布：选择器出现 → 冻结全部动画 → 截图 → 恢复
await page.goto("http://127.0.0.1:48773/", { waitUntil: "domcontentloaded" });
try {
  await page.waitForSelector(".festival-curtain-line", { state: "visible", timeout: 8000 });
  await page.evaluate(() => document.getAnimations().forEach((a) => a.pause()));
  await page.screenshot({ path: OUT + "/13-p132-curtain.png" });
  console.log("curtain caught (frozen)");
  await page.evaluate(() => document.getAnimations().forEach((a) => a.play()));
} catch { console.log("curtain MISSED"); }
await page.waitForTimeout(3200);

// 2) 烟花探针
const probe = () => page.evaluate(() => {
  const c = document.querySelector("canvas.festival-fireworks");
  if (!c) return { found: false };
  const g = c.getContext("2d");
  const d = g.getImageData(0, 0, c.width, c.height).data;
  let n = 0;
  for (let i = 3; i < d.length; i += 4) if (d[i] > 8) n += 1;
  return { found: true, lit: n };
});
let shot = false;
for (let i = 0; i < 16; i += 1) {
  const p = await probe();
  if (p.found && p.lit > 900) { await page.screenshot({ path: OUT + "/14-p132-hero.png" }); console.log("burst shot", p); shot = true; break; }
  await page.waitForTimeout(400);
}
if (!shot) { await page.screenshot({ path: OUT + "/14-p132-hero.png" }); console.log("hero (no burst)", await probe()); }

// 3) 页脚 + 4) 窄屏
await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
await page.waitForTimeout(1500);
await page.screenshot({ path: OUT + "/15-p132-footer.png" });
await page.setViewportSize({ width: 430, height: 932 });
await page.evaluate(() => window.scrollTo(0, 0));
await page.waitForTimeout(1200);
await page.screenshot({ path: OUT + "/16-p132-mobile.png" });
console.log("done");
await browser.close();
