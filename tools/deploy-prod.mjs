#!/usr/bin/env node
/**
 * 波 P129.5：prod 部署接口——发完 tag 后一条命令把线上推到新版本。
 *
 * 走的是服务端本来就有的那套 admin update 接口（契约 §7，update_handlers.go）：
 *   POST /api/auth/login            → token（update.manage 权限账号）
 *   GET  /api/admin/update/check    → current / latest / requires_db_migrate
 *   POST /api/admin/update/apply    → 202 {job_id}（异步 job，api 容器会被 recreate）
 *   GET  /api/admin/update/status   → job 状态机 queued → pulling → … → healthy / failed
 * 不新增服务端代码——缺的只是一个能在我这边（或任何终端）非交互跑完的客户端。
 *
 * 用法：
 *   node tools/deploy-prod.mjs --dry            # 只登录 + check，看 current → latest
 *   node tools/deploy-prod.mjs --yes            # 推到 latest（含迁移自动确认）
 *   node tools/deploy-prod.mjs --yes --target v35.28.2
 *   node tools/deploy-prod.mjs --yes --base http://127.0.0.1:48880   # dev 栈演练
 *
 * 凭据（三选一，CLI 最高）：
 *   --base/--user/--pass 或 --token 参数
 *   APEX_DEPLOY_BASE / APEX_DEPLOY_TOKEN（或 USER/PASS）环境变量
 *   仓库根 .deploy-prod.env（已 gitignore）：
 *     APEX_DEPLOY_BASE=https://www.apexcup.xyz
 *     APEX_DEPLOY_TOKEN=apnx_...        ← 波 P129.6 推荐：只开 update 的机器令牌
 *     APEX_DEPLOY_USER=owner@apexnexus.local   ← 没有令牌时的回落（账号密码登录）
 *     APEX_DEPLOY_PASS=...
 *
 * 令牌在后台「设置 → 部署令牌」创建（只存 sha256，明文只出现一次）。
 *
 * 退出码：0 成功或已最新；2 failed 或回滚；3 轮询超时 / 连续失联；4 配置或登录错。
 * recreate 窗口期 api 会下线几十秒：status 连续失联 90 秒才判死，不然误报。
 *
 * Windows 坑：undici 的 keep-alive socket 还在池里时 process.exit() 会撞
 * libuv 断言（-1073740791）。所以全脚本只设 process.exitCode + 抛 sentinel 展开，
 * 让事件循环自己排干退出——多等几秒，换退出码干净。
 */
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

class DeployExit extends Error {
  constructor(code) {
    super(`deploy-exit-${code}`);
    this.code = code;
  }
}

// ---------- 参数 ----------
const argv = process.argv.slice(2);
const val = (name) => {
  const i = argv.indexOf(name);
  return i >= 0 ? argv[i + 1] : undefined;
};
const dry = argv.includes("--dry");
const yes = argv.includes("--yes");

// ---------- 配置 ----------
const envFile = resolve(ROOT, ".deploy-prod.env");
let fileCfg = {};
try {
  const txt = readFileSync(envFile, "utf8");
  for (const line of txt.split(/\r?\n/)) {
    const m = line.match(/^([A-Z_]+)\s*=\s*(.*)$/);
    if (m) fileCfg[m[1]] = m[2].replace(/^["']|["']$/g, "").trim();
  }
} catch {
  // 没有 env 文件也合法：全靠环境变量与 CLI。
}
const BASE = (val("--base") || process.env.APEX_DEPLOY_BASE || fileCfg.APEX_DEPLOY_BASE || "https://www.apexcup.xyz").replace(/\/+$/, "");
const TOKEN = val("--token") || process.env.APEX_DEPLOY_TOKEN || fileCfg.APEX_DEPLOY_TOKEN || "";
const USER = val("--user") || process.env.APEX_DEPLOY_USER || fileCfg.APEX_DEPLOY_USER || "";
const PASS = val("--pass") || process.env.APEX_DEPLOY_PASS || fileCfg.APEX_DEPLOY_PASS || "";
const TARGET = (val("--target") || "").replace(/^v/, "");
const TIMEOUT_MIN = Number(val("--timeout-min") || 15);

// ---------- HTTP 助手 ----------
async function call(method, path, body, token) {
  const headers = { Accept: "application/json" };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers.Authorization = "Bearer " + token;
  const res = await fetch(BASE + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  let json = null;
  try {
    json = await res.json();
  } catch {
    // 非 JSON 回包（网关 502 文本等）走 status/code 路径。
  }
  return { status: res.status, json, data: json?.data ?? json };
}

async function main() {
  if (!TOKEN && (!USER || !PASS)) {
    console.error("缺凭据：--token / APEX_DEPLOY_TOKEN（推荐），或 --user/--pass、.deploy-prod.env 回落。");
    throw new DeployExit(4);
  }

  // ---------- 1. 登录（令牌通道直接跳过） ----------
  console.log(`base   ${BASE}`);
  let token = TOKEN;
  if (token) {
    console.log(`登录   部署令牌 ${token.slice(0, 12)}… ✓`);
  } else {
    const login = await call("POST", "/api/auth/login", { login: USER, password: PASS });
    if (login.status !== 200 || !login.data?.token) {
      console.error(`✗ [4] 登录失败 http ${login.status}：${login.json?.error?.message ?? "无回包"}`);
      throw new DeployExit(4);
    }
    token = login.data.token;
    console.log(`登录   ${USER} ✓`);
  }

  // ---------- 2. check ----------
  const check = await call("GET", "/api/admin/update/check", undefined, token);
  if (check.status !== 200) {
    const msg = check.json?.error?.message ?? check.json?.message ?? "无回包";
    if (check.status === 401 && TOKEN) {
      console.error(`✗ [4] 令牌被挡 http 401：${msg}——去后台「设置 → 部署令牌」看是不是吊销了。`);
    } else {
      console.error(`✗ [4] check 失败 http ${check.status}：${msg}`);
    }
    throw new DeployExit(4);
  }
  const info = check.data;
  const current = String(info.current_version ?? "").replace(/^v/, "");
  const latest = String(info.latest_version ?? "").replace(/^v/, "");
  console.log(`版本   current v${current || "?"} → latest v${latest || "?"}${info.has_update ? "" : "（已最新）"}`);
  if (info.requires_db_migrate) {
    console.log(`迁移   requires_db_migrate=true：${(info.migrations_added ?? []).join(", ") || "清单空"}`);
  }
  const target = TARGET || latest;
  if (!target) {
    console.error("✗ [4] check 回包没有 latest_version");
    throw new DeployExit(4);
  }
  console.log(`目标   v${target}`);
  if (current === target && !TARGET) {
    console.log("✓ 已最新，不用动。");
    throw new DeployExit(0);
  }

  if (dry) {
    console.log("\n(dry run：不 apply)");
    throw new DeployExit(0);
  }
  if (!yes) {
    console.error("✗ [4] apply 需要 --yes 显式确认（防手滑）；演练用 --dry。");
    throw new DeployExit(4);
  }

  // ---------- 3. apply ----------
  let applied = await call("POST", "/api/admin/update/apply", { target_version: target, confirm_migration: true }, token);
  if (applied.status === 409 && applied.json?.error?.code === "confirm_required") {
    // 缓存里迁移清单与 confirm 位不齐时后端挡一层——重发一次带确认的。
    applied = await call("POST", "/api/admin/update/apply", { target_version: target, confirm_migration: true }, token);
  }
  if (applied.status !== 202) {
    console.error(`✗ [4] apply 失败 http ${applied.status}：${applied.json?.error?.message ?? applied.json?.message ?? "无回包"}`);
    throw new DeployExit(4);
  }
  const jobId = applied.data?.job_id;
  console.log(`apply  202 job ${jobId}，开始轮询 status（上限 ${TIMEOUT_MIN} 分钟）…`);

  // ---------- 4. 轮询 status ----------
  const deadline = Date.now() + TIMEOUT_MIN * 60_000;
  const lostOk = 90_000; // recreate 窗口连续失联容忍
  let lastLost = Date.now();
  let lastState = "";
  for (;;) {
    if (Date.now() > deadline) {
      console.error(`✗ [3] 轮询超时 ${TIMEOUT_MIN} 分钟，job ${jobId} 停在 ${lastState || "?"}`);
      throw new DeployExit(3);
    }
    let st = null;
    try {
      const r = await call("GET", `/api/admin/update/status?job_id=${encodeURIComponent(jobId)}`, undefined, token);
      if (r.status === 200) {
        st = r.data;
        lastLost = Date.now();
      } else if (r.status === 401 || r.status === 403) {
        // recreate 后 token 还有效（同库），401 只可能是凭据问题——直接报。
        console.error(`✗ [4] status http ${r.status}：凭据被挡`);
        throw new DeployExit(4);
      }
    } catch (e) {
      if (e instanceof DeployExit) throw e;
      // 网络层炸了（api 正在 recreate）——进入失联计时。
    }
    if (st) {
      if (st.state !== lastState) {
        console.log(`  job  ${st.state}${st.rolled_back ? "（rolled_back）" : ""}`);
        lastState = st.state;
      }
      if (st.state === "healthy") {
        const after = await call("GET", "/api/admin/update/check", undefined, token);
        const nowVer = String(after.data?.current_version ?? "").replace(/^v/, "");
        if (st.rolled_back) {
          console.error(`✗ [2] job ${jobId} 终态 healthy 但 rolled_back=true——回滚到 v${nowVer}。上 update 页看日志。`);
          throw new DeployExit(2);
        }
        if (nowVer && nowVer !== target) {
          console.error(`✗ [2] job healthy 但 current=v${nowVer} ≠ target v${target}`);
          throw new DeployExit(2);
        }
        console.log(`\n✓ v${target} 上线：job ${jobId} healthy，current v${nowVer}，/api/health 复核中…`);
        const health = await call("GET", "/api/health");
        console.log(health.status === 200 ? "✓ /api/health 200。部署完成。" : `? /api/health http ${health.status}——人看一眼。`);
        throw new DeployExit(0);
      }
      if (st.state === "failed") {
        const tail = (st.logs ?? []).slice(-6).join("\n    ");
        console.error(`✗ [2] job ${jobId} failed（rolled_back=${st.rolled_back}）\n    ${tail || "无日志尾巴"}`);
        throw new DeployExit(2);
      }
    } else if (Date.now() - lastLost > lostOk) {
      console.error(`✗ [3] status 连续失联 90 秒且超出 recreate 窗口，job ${jobId} 停在 ${lastState || "?"}`);
      throw new DeployExit(3);
    }
    await new Promise((r) => setTimeout(r, 5000));
  }
}

try {
  await main();
} catch (e) {
  if (e instanceof DeployExit) process.exitCode = e.code;
  else throw e;
}