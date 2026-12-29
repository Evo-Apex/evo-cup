import { test } from "node:test";
import assert from "node:assert/strict";
import { captains, exercise, options, turns, validAddress } from "./liveapi-smoke.mjs";

const args = ["--isolated-lab"];
const env = {
  LIVEAPI_MODE: "test",
  LIVEAPI_LAB_SIM: "./stub",
  LIVEAPI_LAB_ADMIN_LOGIN: "stub-admin",
  LIVEAPI_LAB_ADMIN_PASSWORD: "stub-a",
  LIVEAPI_LAB_CAPTAIN_A_PASSWORD: "stub-b",
  LIVEAPI_LAB_CAPTAIN_B_PASSWORD: "stub-c",
};
const host = "ws://127.0.0.1:48890";
const address = host + "/liveapi/v1/" + "A".repeat(43);

test("只接受显式隔离开关、固定顺序、测试环境及合法端口", () => {
  assert.equal(options(args, env).port, 48890);
  assert.deepEqual(options([...args, "--orders=balanced,straight"], env).orders, ["balanced", "straight"]);
  for (const a of [[], ["--orders=snake"], [...args, "--host=localhost"], [...args, "--orders=snake,snake"],
    [...args, "--orders=__proto__"], [...args, "--orders="], [...args, "--isolated-lab"]]) {
    assert.throws(() => options(a, env));
  }
  for (const port of ["48890/api", "0", "65536", " 8080 ", "80@localhost", "48890\n"]) {
    assert.throws(() => options(args, { ...env, LIVEAPI_LAB_PORT: port }));
  }
  for (const key of Object.keys(env)) assert.throws(() => options(args, { ...env, [key]: "" }));
  assert.throws(() => options(args, { ...env, LIVEAPI_MODE: "live" }));
  assert.throws(() => options(args, { ...env, LIVEAPI_LAB_SIM: "//server/stub" }));
});

test("只把原样的本机同端口临时地址传给模拟器", () => {
  assert.ok(validAddress(address, 48890));
  for (const bad of [null, address.replace("127.0.0.1", "localhost"), address.replace("ws:", "wss:"),
    address.replace(":48890", ":48891"), address.replace(":48890", ":48890@example.invalid"),
    address + "#", address + "\n", address + "?forward", address.replace("/v1/", "/v2/"),
    address.replace("AAA", "%41"), address.slice(0, -1)]) assert.equal(validAddress(bad, 48890), false);
});

test("模拟多人必须同时声明 lineup 环境和独立开关，不允许传选点场次或操作已有连接", async () => {
  const multi = { ...env, LIVEAPI_MODE: "lineup", LIVEAPI_LAB_CAPTAIN_A_PASSWORD: undefined };
  const flags = [...args, "--lineup"];
  assert.equal(options(flags, multi).lineup, true);
  assert.throws(() => options(flags, env));
  assert.throws(() => options(args, multi));
  assert.throws(() => options([...flags, "--orders=snake"], multi));
  assert.throws(() => options(flags, { ...multi, LIVEAPI_MODE: "live" }));
  const called = [];
  const api = async (_label, path) => {
    called.push(path);
    if (path === "/auth/login") return { token: "stub", user: { role: "admin" } };
    if (path === "/admin/liveapi") return {
      mode: "lineup", origin: host, events: [{ id: "e70ca000-1ab0-4000-8000-000000000001", status: "ongoing" }],
    };
    return [{ session: { bound: "" } }];
  };
  await assert.rejects(exercise(flags, multi, api), /演练赛已有绑定/);
  assert.deepEqual(called, ["/auth/login", "/admin/liveapi", "/admin/liveapi/clients"]);
});

test("两支演练队分别验证顺序、蛇形与三图均衡", () => {
  for (const [a, b] of [captains, [...captains].reverse()]) {
    const ab = [a.teamId, b.teamId], ba = [b.teamId, a.teamId];
    assert.deepEqual(turns("straight", a.teamId), [ab, ab, ab]);
    assert.deepEqual(turns("snake", a.teamId), [ab, ba, ab]);
    assert.deepEqual(turns("balanced", a.teamId), [ab, ba, ba]);
    assert.throws(() => turns("snake", "not-a-lab-team"));
  }
});

// 只在内存里应答。保留一个旧客户端，用于检查任何退出路径都不会操作它。
function mock(fault) {
  const orders = ["straight", "snake", "balanced"];
  const events = orders.map((order, i) => ({
    id: "e70ca000-1ab0-4000-8000-00000000001" + (i + 1), status: "checkin", order,
    title: "队长选点演练 · " + ["顺序", "蛇形", "三图均衡"][i],
  }));
  const playlists = ["des_new_spawn_pm", "tropic_new_spawn_pm", "oly_new_spawn_pm"];
  const maps = ["worlds-edge", "storm-point", "olympus"];
  const storm = playlists[1];
  const client = "10000000-0000-4000-8000-000000000001";
  const old = { id: "10000000-0000-4000-8000-000000000002", label: "old", session: { bound: "" } };
  const clients = "/admin/liveapi/clients";
  const log = { reset: 0, picks: 0, save: 0, apply: 0, restore: 0, revoke: 0, stop: 0, start: 0, stale: 0 };
  const blank = {
    settings: { playlistName: storm }, players: 1, observers: 1,
    teams: Array.from({ length: 20 }, (_, i) => ({ id: i + 2, name: "", players: 0, spawnPoint: 0 })),
    legends: [{ reference: "pathfinder", banned: false }],
  };
  const session = { ticket: 1, bound: "", status: { format: "JSON", version: "LiveAPI 2.4" }, undo: false };
  const start = (_sim, url) => {
    assert.equal(url, address);
    log.start++;
    return { check() {}, stop() { log.stop++; } };
  };
  let own, current, saved, teams, queue;
  function board(user) {
    return {
      mode: "draft", order: current.order, teams, maps: maps.map((id) => ({ id })), seconds: 90,
      now: "2026-01-01T00:00:30Z", startAt: "2026-01-01T00:00:00Z",
      phase: queue.length ? "picking" : "done", current: queue[0], rounds: turns(current.order, teams[1].teamId),
      myTeamId: user, canManage: user === "admin", turnEnds: "2026-01-01T00:02:00Z",
    };
  }
  function api(_label, path, token, body, expected = 200, method) {
    if (path === "/auth/login") {
      if (body.login === env.LIVEAPI_LAB_ADMIN_LOGIN) return { token: "admin", user: { role: "admin" } };
      const c = captains.find((x) => x.login === body.login);
      return { token: c.teamId, user: { role: "captain", id: c.userId, username: c.login } };
    }
    if (path === "/admin/liveapi") return { origin: host, mode: fault === "live" ? "live" : "test", events };
    if (path === clients) {
      if (!body) return own ? [old, own] : [old];
      own = { id: client, label: body.label, session };
      if (fault === "lost") throw new Error("签发响应中断");
      return { id: fault === "reuse" ? old.id : client, url: fault === "redirect" ? address + "?" : address };
    }
    if (path === clients + "/" + client + "/revoke") {
      assert.ok(own);
      own = null;
      log.revoke++;
      return { revoked: true };
    }
    const event = events.find((x) => path === "/admin/liveapi/events/" + x.id);
    if (event) {
      if (event !== current) {
        current = event;
        saved = { revision: 0 };
        teams = captains.map(({ teamId, name, tag }) => ({ teamId, name, tag, picks: {} }));
        if (fault === "foreign") teams[1].teamId = "other";
        queue = ["initial"];
      }
      if (method === "PUT") {
        log.save++;
        assert.equal(body.source, "new");
        saved = { ...body, revision: 1 };
        return { revision: 1 };
      }
      const slots = teams.map((t, i) => ({
        teamId: t.teamId, name: t.name, slot: i === 0 ? 2 : 20,
        spots: Object.fromEntries(maps.map((m, j) => [playlists[j], t.picks[m]])),
      }));
      return { ...event, next: 1, total: 3, source: queue.length ? "old" : "new", plan: saved, roster: teams,
        landing: { mode: "draft", done: !queue.length && fault !== "pending", order: event.order, maps, slots } };
    }
    const landing = "/tournaments/" + current.id + "/landing";
    if (path === landing) return board(token);
    if (path === landing + "/reset") {
      log.reset++;
      assert.equal(token, "admin");
      queue = turns(current.order, teams[1].teamId).flat();
      return board(token);
    }
    if (path === landing + "/pick") {
      const status = !token ? 401 : token !== queue[0] ? 403 :
        body.turnEnds !== board(token).turnEnds || teams.some((t) => t.picks[body.map] === body.spot) ? 409 : 200;
      assert.equal(expected, status);
      if (status !== 200) return;
      assert.equal(body.expectedTeam, queue.shift());
      teams.find((t) => t.teamId === token).picks[body.map] = body.spot;
      log.picks++;
      return board(token);
    }
    assert.equal(path, clients + "/" + client + "/room");
    assert.equal(token, "admin");
    assert.equal(body.event, current.id);
    assert.equal(body.ticket, session.ticket);
    if (body.action === "bind") {
      session.bound = current.id;
      session.room = structuredClone(blank);
    } else if (body.action === "unbind") session.bound = "";
    else if (body.action === "apply" || body.action === "restore") {
      if (body.action === "apply") {
        assert.equal(body.scope, "lineup");
        assert.equal(body.playlist, storm);
        assert.equal(body.revision, 1);
        if (body.source === "old") {
          assert.equal(expected, 409);
          log.stale++;
          return;
        }
        assert.equal(body.source, "new");
        for (const slot of saved.slots) {
          const team = session.room.teams[slot.slot - 1];
          team.name = slot.name;
          team.spawnPoint = slot.spots[storm] === "checkpoint" ? 1 : 23;
        }
        if (fault === "untouched") session.room.teams[0].name = "unexpected";
      } else session.room = structuredClone(blank);
      session.undo = body.action === "apply";
      session.job = { id: session.ticket, action: body.action, state: "done" };
      log[body.action]++;
    } else assert.equal(body.action, "read");
    session.ticket++;
    return session;
  }
  return { log, run: () => exercise(args, env, (...params) => structuredClone(api(...params)), start, () => {}) };
}

test("三场共 18 次本人选点，核对非连续队号、过期来源、保存、还原及撤销", async () => {
  const { log, run } = mock();
  await run();
  assert.deepEqual(log, { reset: 3, picks: 18, save: 3, apply: 3, restore: 3, revoke: 1, stop: 1, start: 1, stale: 3 });
});

test("非隔离站、旧连接、外站地址、其他队伍和未完成选点均停止，异常也清理本轮客户端", async () => {
  for (const fault of ["live", "reuse", "redirect", "lost", "foreign", "pending", "untouched"]) {
    const { log, run } = mock(fault);
    await assert.rejects(run);
    assert.equal(log.reset, ["pending", "untouched"].includes(fault) ? 1 : 0, fault);
    assert.equal(log.save, fault === "untouched" ? 1 : 0, fault);
    assert.equal(log.restore, fault === "untouched" ? 1 : 0, fault);
    assert.equal(log.start, ["pending", "untouched", "foreign"].includes(fault) ? 1 : 0, fault);
    assert.equal(log.stop, log.start);
    assert.equal(log.revoke, fault === "live" ? 0 : 1, fault);
  }
});
