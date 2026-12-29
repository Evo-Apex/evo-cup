#!/usr/bin/env node
// 仅限隔离演练库。会重抽指定演练赛、保存裁判方案并还原本次创建的模拟大厅。
// 先为所需顺序执行 liveapi-fixture --seed-draft --draft-order=...，再用
// node tools/liveapi-smoke.mjs --isolated-lab [--orders=straight,snake,balanced]。
// 独立多人演练用 --isolated-lab --lineup，只使用 --seed-lab 的固定 20 队。
import { spawn } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { request } from "node:http";
import { resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import { isDeepStrictEqual as equal } from "node:util";

const base = "e70ca000-1ab0-4000-8000-000000000001";
const events = {
  straight: "e70ca000-1ab0-4000-8000-000000000011",
  snake: "e70ca000-1ab0-4000-8000-000000000012",
  balanced: "e70ca000-1ab0-4000-8000-000000000013",
};
const maps = [
  { id: "worlds-edge", playlist: "des_new_spawn_pm", picks: ["skyhook-east", "overlook"] },
  { id: "storm-point", playlist: "tropic_new_spawn_pm", picks: ["checkpoint", "mountain-lift"] },
  { id: "olympus", playlist: "oly_new_spawn_pm", picks: ["carrier", "elysium"] },
];
const storm = maps[1].playlist;
const clientsPath = "/admin/liveapi/clients";
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

// 与 liveapi-fixture 的 seedID 同一 UUID v5 命名空间，不能按显示名认领队伍。
function seedID(kind, n) {
  const bytes = createHash("sha1").update(Buffer.from(base.replaceAll("-", ""), "hex"))
    .update(kind + "/" + n).digest().subarray(0, 16);
  bytes[6] = (bytes[6] & 15) | 0x50;
  bytes[8] = (bytes[8] & 63) | 0x80;
  return bytes.toString("hex").replace(/(.{8})(.{4})(.{4})(.{4})(.{12})/, "$1-$2-$3-$4-$5");
}

export const captains = [
  { login: "lab_captain_a", name: "演练蓝队", tag: "LABBLUE", key: "LIVEAPI_LAB_CAPTAIN_A_PASSWORD" },
  { login: "lab_captain_b", name: "演练橙队", tag: "LABORNG", key: "LIVEAPI_LAB_CAPTAIN_B_PASSWORD" },
].map((c, i) => ({ ...c, teamId: seedID("draft-team", i + 1), userId: seedID("draft-user", 3 * i + 1) }));

// 所有路径标签均为脚本内常量。不打印异常对象、地址、响应正文或子进程输出。
class Failure extends Error {
  constructor(label, status) {
    super(label + (Number.isInteger(status) ? " HTTP " + status : ""));
  }
}
function check(ok, label, status) {
  if (!ok) throw new Failure(label, status);
}

export function options(args, env) {
  const lineup = args.includes("--lineup");
  const orderArg = args.find((x) => x.startsWith("--orders="));
  check(args.includes("--isolated-lab") && args.length === (orderArg || lineup ? 2 : 1), "隔离演练开关");
  const orders = lineup ? [] : orderArg ? orderArg.slice(9).split(",") : Object.keys(events);
  check(orders.every((x) => Object.hasOwn(events, x)) && new Set(orders).size === orders.length, "演练顺序");
  const port = env.LIVEAPI_LAB_PORT ?? "48890";
  check(env.LIVEAPI_MODE === (lineup ? "lineup" : "test") &&
    /^[1-9]\d{0,4}$/.test(port) && Number(port) <= 65535, "隔离环境");
  const sim = env.LIVEAPI_LAB_SIM;
  check(sim && sim.trim() === sim && !/^[\\/]{2}/.test(sim) && !sim.includes("\0"), "模拟器路径");
  check(env.LIVEAPI_LAB_ADMIN_LOGIN && env.LIVEAPI_LAB_ADMIN_PASSWORD &&
    (lineup || captains.every((c) => env[c.key])), "演练登录参数");
  return { orders, lineup, port: Number(port), sim: resolve(sim) };
}

export function validAddress(raw, port) {
  const prefix = "ws://127.0.0.1:" + port + "/liveapi/v1/";
  return typeof raw === "string" && raw.startsWith(prefix) && raw.length === prefix.length + 43 &&
    /^[A-Za-z0-9_-]{43}$/.test(raw.slice(prefix.length));
}

// 直接指定回环 IP 和端口。node:http 不跟随重定向，不使用浏览器 cookie。
function localAPI(port) {
  return async (label, path, token, body, expected = 200, method = body ? "POST" : "GET") => {
    try {
      const headers = { Accept: "application/json" };
      if (token) headers.Authorization = "Bearer " + token;
      const payload = body ? Buffer.from(JSON.stringify(body)) : undefined;
      if (body) {
        headers["Content-Type"] = "application/json";
        headers["Content-Length"] = payload.length;
      }
      const res = await new Promise((accept, reject) => {
        const req = request({ hostname: "127.0.0.1", port, path: "/api" + path, method, headers,
          agent: false, signal: AbortSignal.timeout(16000) }, accept);
        req.on("error", reject);
        req.end(payload);
      });
      if (res.statusCode !== 200 || expected !== 200) {
        res.resume();
        check(res.statusCode === expected, label, res.statusCode);
        return;
      }
      const chunks = [];
      let size = 0;
      for await (const chunk of res) {
        size += chunk.length;
        check(size <= 2 * 1024 * 1024, label);
        chunks.push(chunk);
      }
      const json = JSON.parse(Buffer.concat(chunks).toString("utf8"));
      check(json.data != null, label);
      return json.data;
    } catch (err) {
      throw err instanceof Failure ? err : new Failure(label);
    }
  };
}

function launch(sim, address, lineup) {
  // 只交付本次临时连接，不向模拟器继承管理员或队长登录环境变量。
  const args = ["-playlist", storm, "-split-ack", "-duration", "8m"];
  if (lineup) args.push("-squads", "20", "-ban-pathfinder", "-rtt", "260ms", "-team-cooldown", "130ms", "-miss-team-once", "7");
  const child = spawn(sim, args, {
    shell: false, windowsHide: true, stdio: ["pipe", "ignore", "ignore"],
    env: process.platform === "win32" ? { SystemRoot: process.env.SystemRoot } : {},
  });
  let exited = false;
  child.on("error", () => { exited = true; });
  child.on("close", () => { exited = true; });
  child.stdin?.on("error", () => { exited = true; });
  child.stdin?.end(address + "\n");
  return {
    check: () => check(!exited && child.exitCode == null, "模拟器运行"),
    stop: () => { if (child.pid && child.exitCode == null && !child.signalCode) child.kill(); },
  };
}

function verifyTeams(teams) {
  check(teams?.length === 2 && captains.every((c) => teams.some((t) =>
    t.teamId === c.teamId && t.name === c.name && t.tag === c.tag)), "固定演练队伍");
}

function verifyEvent(event, order) {
  check(event?.id === events[order] && event.status === "checkin" && event.title === "队长选点演练 · " + ({ straight: "顺序", snake: "蛇形", balanced: "三图均衡" })[order] &&
    event.next === 1 && event.total === 3 && event.landing.mode === "draft" && event.landing.order === order &&
    equal(event.landing.maps, maps.map((m) => m.id)), "选点赛核对");
  verifyTeams(event.roster);
}

function verifyBoard(view, order) {
  check(view?.mode === "draft" && view.order === order && view.seconds === 90 &&
    equal(view.maps.map((m) => m.id), maps.map((m) => m.id)), "选点板核对");
  verifyTeams(view.teams);
}

export function turns(order, first) {
  check(Object.hasOwn(events, order) && captains.some((c) => c.teamId === first), "首轮队伍");
  const other = captains.find((c) => c.teamId !== first).teamId;
  const ab = [first, other], ba = [other, first];
  return [ab, order === "straight" ? ab : ba, order === "balanced" ? ba : ab];
}

async function draft(api, admin, tokens, before, order) {
  const path = "/tournaments/" + events[order] + "/landing";
  for (const c of captains) {
    const view = await api("队长身份", path, tokens.get(c.teamId));
    verifyBoard(view, order);
    check(view.myTeamId === c.teamId && view.canManage === false, "队长身份");
    check(Date.parse(view.now) < Date.parse(view.startAt) + 110 * 60000, "选点窗口已过期");
  }
  let board = await api("管理员重抽", path + "/reset", admin, {});
  verifyBoard(board, order);
  const rounds = turns(order, board.current);
  check(board.canManage && board.phase === "picking" && equal(board.rounds, rounds) &&
    board.teams.every((t) => Object.keys(t.picks).length === 0), "重抽轮次");
  // 重跑时交换两队落点，确保能观察到真实的来源变化。
  const previous = before.roster.find((r) => r.teamId === captains[0].teamId);
  const flip = previous.picks?.["storm-point"] === maps[1].picks[0] ? 1 : 0;
  const picks = new Map(captains.map((c) => [c.teamId, {}]));
  for (const [i, teamId] of rounds.flat().entries()) {
    const m = maps[Math.floor(i / 2)];
    const index = captains.findIndex((c) => c.teamId === teamId);
    const token = tokens.get(teamId);
    const spot = m.picks[index ^ flip];
    check(board.phase === "picking" && board.current === teamId && board.turnEnds, "当轮选点权");
    const body = { map: m.id, spot, expectedTeam: teamId, turnEnds: board.turnEnds };
    if (i === 0) {
      await api("匿名抢选拦截", path + "/pick", null, body, 401);
      await api("越权抢选拦截", path + "/pick", tokens.get(captains[1 - index].teamId), body, 403);
      await api("过期轮次拦截", path + "/pick", token, { ...body, turnEnds: "2000-01-01T00:00:00Z" }, 409);
    }
    if (i === 1) {
      await api("落点冲突拦截", path + "/pick", token, { ...body, spot: m.picks[1 - (index ^ flip)] }, 409);
    }
    board = await api("队长本人选点", path + "/pick", token, body);
    picks.get(teamId)[m.id] = spot;
    check(board.myTeamId === teamId && !board.canManage && board.teams.every((t) =>
      equal(t.picks, picks.get(t.teamId)) && !t.random?.length), "队长落点回读");
  }
  check(board.phase === "done" && !board.current, "三轮选点完成");
  return picks;
}

function planFor(event, picks) {
  check(event.landing.done === true && event.landing.slots?.length === 2, "选点待完成");
  const slots = event.landing.slots;
  for (const team of event.roster) {
    const slot = slots.find((s) => s.teamId === team.teamId);
    check(slot?.name && equal(team.picks, picks.get(team.teamId)) && !Object.values(team.random ?? {}).some(Boolean) &&
      maps.every((m) => slot.spots[m.playlist] === team.picks[m.id]), "裁判同步三图落点");
  }
  return { ...event.plan, source: event.source, slots };
}


async function savePicks(api, admin, tokens, order) {
  const path = "/admin/liveapi/events/" + events[order];
  const before = await api("选点赛核对", path, admin);
  verifyEvent(before, order);
  const picks = await draft(api, admin, tokens, before, order);
  const event = await api("裁判读取", path, admin);
  verifyEvent(event, order);
  check(Boolean(before.source) && event.source && event.source !== before.source &&
    event.plan.revision === before.plan.revision, "站内来源更新");
  const plan = planFor(event, picks);
  const saved = await api("裁判保存", path, admin, plan, 200, "PUT");
  const after = await api("裁判回读", path, admin);
  check(after.landing.done && saved.revision === plan.revision + 1 && after.plan.revision === saved.revision &&
    after.source === plan.source && after.plan.source === plan.source && equal(after.plan.slots, plan.slots), "裁判方案一致");
  return { id: event.id, slots: plan.slots, source: plan.source, stale: before.source, revision: saved.revision };
}

function target(room, slots) {
  check(room?.players === 1 && room.observers === 1 && room.settings.playlistName === storm &&
    room.teams.length === 20 && room.teams.every((t, i) =>
      t.id === i + 2 && t.players === 0 && t.spawnPoint === 0 && t.name === "") &&
    room.legends.length > 0 && room.legends.every((l) => l.banned === false), "模拟空房基线");
  const result = structuredClone(room);
  for (const s of slots) {
    const t = result.teams[s.slot - 1];
    check(t?.id === s.slot + 1 && !t.name, "裁判队号");
    t.name = s.name;
    t.spawnPoint = { checkpoint: 1, "mountain-lift": 23 }[s.spots[storm]];
    check(Number.isInteger(t.spawnPoint), "风暴点编号");
  }
  return result;
}

async function lineupPlan(api, admin, index) {
  const path = "/admin/liveapi/events/" + base;
  const e = await api("20 队演练赛", path, admin);
  const map = index.maps.find((m) => m.playlist === storm);
  check(e.id === base && e.title === "LiveAPI 房间演练赛" && e.status === "ongoing" && e.total === 4 &&
    e.landing?.done && e.roster.length === 20 && e.landing.slots?.length === 20 && e.source &&
    e.source === e.plan.source && map?.id === "storm-point", "固定 20 队演练赛");
  const slots = e.landing.slots;
  const targets = [];
  for (let n = 1; n <= 20; n++) {
    const row = e.roster.find((r) => r.teamId === seedID("team", n));
    check(row?.tag === "LAB" + String(n).padStart(2, "0"), "固定演练队号");
    const slot = slots.find((s) => s.teamId === row.teamId);
    const point = map.spots.find((s) => s.id === row.picks[map.id]);
    check(slot?.name && point?.number > 0 && slot.spots[storm] === point.id, "已完成的演练赛选点");
    targets.push({ id: slot.slot + 1, name: slot.name, spawnPoint: point.number, players: 3 });
  }
  if (e.plan.revision === 0) {
    await api("首次保存演练赛", path, admin, { ...e.plan, slots }, 200, "PUT");
  }
  const after = await api("确认 20 队配置", path, admin);
  check(after.plan.revision > 0 && after.plan.source === e.source && after.source === e.source &&
    equal(after.plan.slots, slots), "已保存的演练方案与站内选点不一致");
  return { id: base, targets, stale: "old", revision: after.plan.revision, source: e.source };
}

function multiplayerTarget(room, plan, announcement) {
  check(room.players === 61 && room.observers === 1 && room.settings.playlistName === storm &&
    announcement === "Legends Ban: Pathfinder" && room.teams.length === 20 &&
    room.teams.every((t, i) => t.id === i + 2 && t.players === 3 && !t.name && t.spawnPoint === 0),
  "模拟多人房基线");
  const expected = structuredClone(room);
  expected.teams = plan.targets.slice().sort((a, b) => a.id - b.id);
  return expected;
}

async function poll(label, read, ready) {
  const until = Date.now() + 45000;
  do {
    const session = await read();
    if (ready(session)) return session;
    await delay(600);
  } while (Date.now() < until);
  throw new Failure(label);
}

async function syncRoom(api, admin, roomPath, session, read, plan, progress) {
  async function act(action, extra = {}, status = 200) {
    check(session?.ticket && !session.busy, "模拟器会话");
    const next = await api("模拟房间 " + action, roomPath, admin,
      { action, ticket: session.ticket, event: plan.id, ...extra }, status);
    if (status === 200) session = next;
  }
  async function run(action, extra) {
    await act(action, extra);
    const job = session.job;
    check(job?.id && job.action === action && session.bound === plan.id, "模拟房间任务");
    session = await poll("模拟房间 " + action, read, (s) => {
      check(s?.bound === plan.id && s.job?.id === job.id, "模拟房间任务变更");
      return !s.busy;
    });
    check(session.job.state === "done" && session.undo === (action === "apply"), "模拟房间 " + action);
  }

  await act("bind");
  check(session.bound === plan.id && !session.undo, "模拟房间绑定");
  const baseline = session.room;
  const expected = plan.targets ? multiplayerTarget(baseline, plan, session.announcement) : target(baseline, plan.slots);
  const request = { scope: "lineup", playlist: storm, revision: plan.revision, source: plan.source };
  try {
    await act("apply", { ...request, source: plan.stale }, 409);
    if (plan.targets) {
      for (const scope of ["all", "names", "bans", "drops"]) {
        await act("apply", { ...request, scope, game: 2, expectedBans: ["pathfinder"] }, 409);
      }
      await act("announce", { announcement: session.announcement }, 409);
      await act("apply", { ...request, playlist: "oly_new_spawn_pm" }, 409);
      await act("apply", { ...request, replaceStale: true }, 409);
      await act("read");
      check(!session.undo && equal(session.room, baseline), "拒绝越权指令后大厅保持不变");
    }
    await run("apply", request);
    if (plan.targets) {
      check(session.job.done === 40 && session.job.retried > 0, "40 项及故障补写");
      progress("模拟 61 人房，40 项核对通过，补写 " + session.job.retried + " 项，耗时 " + session.job.durationMs + " 毫秒。");
      await run("apply", request);
      check(session.job.done === 0 && session.job.total === 0, "再次应用零写入");
    }
    await act("read");
    check(session.undo && equal(session.room, expected), "只推队名与当前图落点");
  } finally {
    if (session?.undo && !session.busy && session.bound === plan.id) {
      await run("restore");
      await act("read");
      check(!session.undo && equal(session.room, baseline), "模拟房间还原");
    }
  }
  await act("unbind");
  check(!session.bound && !session.undo, "模拟房间解绑");
  return session;
}

// api 与 start 两个边界由离线测试替换，命令行不接受任何自定义地址或凭据参数。
export async function exercise(args, env, api, start = launch, progress = console.log) {
  const config = options(args, env);
  api ??= localAPI(config.port);
  const login = (name, password) => api("登录", "/auth/login", null, { login: name, password });
  const auth = await login(env.LIVEAPI_LAB_ADMIN_LOGIN, env.LIVEAPI_LAB_ADMIN_PASSWORD);
  const admin = auth.token;
  check(admin && auth.user.role === "admin", "演练管理员");
  const index = await api("隔离环境", "/admin/liveapi", admin);
  const selected = config.lineup ? [base] : config.orders.map((o) => events[o]);
  check(index.mode === (config.lineup ? "lineup" : "test") && index.origin === "ws://127.0.0.1:" + config.port &&
    index.events.every((e) => [base, ...Object.values(events)].includes(e.id)) &&
    selected.every((id) => index.events.some((e) =>
      e.id === id && e.status === (config.lineup ? "ongoing" : "checkin"))), "隔离演练赛事");
  const tokens = new Map();
  for (const c of config.lineup ? [] : captains) {
    const { user, token } = await login(c.login, env[c.key]);
    check(token && user.role === "captain" && user.id === c.userId && user.username === c.login, "固定演练队长");
    tokens.set(c.teamId, token);
  }
  const list = () => api("客户端列表", clientsPath, admin);
  const previous = await list();
  const old = new Set(previous.map((c) => c.id));
  check(previous.every((c) => config.lineup ? !c.session : !selected.includes(c.session?.bound)), "演练赛已有绑定");
  const multiplayer = config.lineup ? await lineupPlan(api, admin, index) : undefined;
  const label = "smoke-" + randomUUID().replaceAll("-", "").slice(0, 28);
  let own, child;
  try {
    const issued = await api("签发临时连接", clientsPath, admin, { label });
    check(uuid.test(issued.id) && !old.has(issued.id), "临时连接标识");
    own = issued.id;
    check(validAddress(issued.url, config.port), "临时连接地址");
    child = start(config.sim, issued.url, config.lineup);
    const read = async () => {
      child.check();
      const client = (await list()).find((c) => c.id === own && c.label === label);
      check(client, "识别临时连接");
      return client.session;
    };
    let session = await poll("模拟器连接", read, (s) => s?.ticket && s.status?.version);
    check(session.status.format === "JSON" && session.status.version === "LiveAPI 2.4" &&
      !session.status.inGame && !session.bound && !session.busy && !session.undo, "模拟器初始状态");
    if (multiplayer) {
      await syncRoom(api, admin, clientsPath + "/" + own + "/room", session, read, multiplayer, progress);
      progress("多人演练通过，越权拦截、重复推送、保留原禁用与还原均已核对。");
    }
    for (const order of config.orders) {
      const plan = await savePicks(api, admin, tokens, order);
      session = await syncRoom(api, admin, clientsPath + "/" + own + "/room", session, read, plan);
      progress(order + " 通过，6 次本人选点、三图保存、拒绝旧来源、两队同步和还原均已核对。");
    }
  } finally {
    try {
      // 签发响应中断时，仅按本轮随机标签找回新建记录，绝不撤销之前的客户端。
      if (!own) {
        const matches = (await list()).filter((c) => c.label === label && uuid.test(c.id) && !old.has(c.id));
        if (matches.length === 1) own = matches[0].id;
      }
      if (own) {
        const result = await api("撤销临时连接", clientsPath + "/" + own + "/revoke", admin, {});
        check(result.revoked && !(await list()).some((c) => c.id === own), "核对临时连接撤销");
      }
    } finally {
      child?.stop();
    }
  }
  progress("临时模拟器已关闭，专属连接已撤销。");
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  try {
    await exercise(process.argv.slice(2), process.env);
  } catch (err) {
    console.error("演练未通过 · " + (err instanceof Failure ? err.message : "内部校验"));
    process.exitCode = 1;
  }
}
