// LiveAPI 连接设置页截图：折叠 → 展开填写 → 保存热切（事件驱动版）
const { createRequire } = require("module");
const req = createRequire("D:/ApexNexus/frontend/");
const { chromium } = req("playwright-core");
const fs = require("fs");
const OUT = "D:/ApexNexus/shots-liveapi";
fs.mkdirSync(OUT, { recursive: true });

(async () => {
  const browser = await chromium.launch({
    headless: true,
    executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe",
  });
  const page = await browser.newPage({ viewport: { width: 1500, height: 950 }, deviceScaleFactor: 2 });
  page.on("pageerror", (e) => console.log("PAGE-ERR:", String(e).slice(0, 150)));

  await page.goto("http://127.0.0.1:48773/admin/liveapi", { waitUntil: "domcontentloaded" });

  // 先等 SPA 渲染出「登录表单」或「设置条」之一，再决定走哪条路
  await page.waitForSelector("form, .la-settings-bar", { timeout: 20000 });

  // 登录（事件驱动：等 URL 离开 /login）
  if (await page.$("form")) {
    await page.waitForSelector("form input", { timeout: 15000 });
    const inputs = await page.$$("form input");
    await inputs[0].fill("123");
    await inputs[1].fill("123");
    await page.waitForTimeout(300);
    await (await page.$('form button[type="submit"]')).click();
    await page
      .waitForFunction(() => !location.pathname.startsWith("/login"), { timeout: 15000 })
      .catch(() => console.log("login 跳转超时，当前:", page.url()));
    console.log("登录后 URL:", page.url());
    if (!page.url().includes("liveapi")) {
      await page.goto("http://127.0.0.1:48773/admin/liveapi", { waitUntil: "domcontentloaded" });
    }
  }

  await page.waitForSelector(".la-settings-bar", { timeout: 25000 });
  await page.waitForTimeout(1200);
  await page.screenshot({ path: OUT + "/01-collapsed.png" });
  console.log("01 ok");

  // 展开
  await page.click(".la-settings-bar");
  await page.waitForSelector(".la-settings-body", { timeout: 8000 });
  await page.waitForTimeout(600);

  // 填写：模式=正式控房、入口、PSK
  await page.selectOption(".la-settings-grid select", "live");
  await page.fill('input[placeholder="wss://evo.apexcup.xyz"]', "wss://evo.apexcup.xyz");
  const psk = await page.$('input[type="password"]');
  if (psk) await psk.fill("Cup2026-LivePSK");
  await page.waitForTimeout(400);
  await page.screenshot({ path: OUT + "/02-expanded.png" });
  console.log("02 ok");

  // 保存 → 热切
  await page.click('button:has-text("保存设置")');
  await page.waitForTimeout(2500);
  await page.screenshot({ path: OUT + "/03-saved.png" });
  console.log("03 ok");

  await browser.close();
})().catch((e) => {
  console.error(e.message);
  process.exit(1);
});