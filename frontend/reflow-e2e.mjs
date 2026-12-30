// reflow-e2e.mjs —— 波 P139 删队重排 dev 全链：建场 → 正常导入 23727 →
// 重排预览 → 确认 → 幂等重提交 → 回滚 → 再确认。
import { readFileSync } from "node:fs";

const API = "http://localhost:48880";
const DIR = "D:/ApexNexus/backend/internal/service/testdata/reflow23727";
const T = process.argv[2] || "57530201-15fc-420d-ad87-1f4707d47bd1";

const token = (await (await fetch(`${API}/api/auth/login`, {
  method: "POST", headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ login: "123", password: "123" }),
}).then((r) => r.json())).data?.token);
const H = { "Content-Type": "application/json", Authorization: `Bearer ${token}` };

const files = [
  "23727_1.csv", "23727_2.csv", "23727_3.csv", "23727_4.csv", "23727_5.csv", "23727_6.csv",
  "23727_overall.csv", "23727_overall (1).csv",
].map((name) => ({ name, text: readFileSync(`${DIR}/csv/${name}`, "utf8") }));
const manifest = JSON.parse(readFileSync(`${DIR}/23727_名次清单.json`, "utf8"));

async function post(path, body) {
  const r = await fetch(API + path, { method: "POST", headers: H, body: JSON.stringify(body) });
  const j = await r.json();
  return { status: r.status, j };
}
async function get(path) {
  const r = await fetch(API + path, { headers: H });
  return { status: r.status, j: await r.json() };
}

// ① 建场（没传 tournamentId 时）。
let tid = T;
if (!tid) {
  const made = await post("/api/admin/tournaments", {
    title: "Evo 金属杯 #3 · 重排 e2e", slug: "reflow-e2e-" + Date.now(), status: "finished",
    startsAt: new Date(Date.now() + 86400000 * 2).toISOString(), format: "points", mode: "battle_royale", maxTeams: 20,
  });
  tid = made.j.data?.tournament?.id ?? made.j.data?.id;
  console.log("tournament:", tid, made.status);
}

// ② 正常导入 23727（final + 0.8 权重）。
const teamNames = manifest.orders[0].filter(Boolean);
const imp = await post("/api/admin/elo/imports", {
  tournamentId: tid, title: "Evo 金属杯 #3", playedAt: new Date(Date.now() + 43200000).toISOString(),
  eloWeight: 0.8, final: true, files, teams: Object.fromEntries(teamNames.map((n) => [n, "-"])),
});
console.log("import:", imp.status, (imp.j.data ?? imp.j).error?.message ?? "");

// ③ 重排预览。
const prev = await post("/api/admin/elo/reflow/preview", {
  tournamentId: tid, label: "e2e 第一版", files, orders: manifest.orders, dqTeams: [], mode: "reflow",
});
const pv = prev.j.data?.preview ?? prev.j.preview;
console.log("preview:", prev.status, "| audit:", pv?.result?.audit?.length, "| elo rows:", pv?.elo?.length, "| teams:", pv?.teams?.length);
console.log("  CTG/CRG/LPG/AG:", (pv?.teams ?? []).filter((t) => ["CTG", "CRG", "LPG", "AG"].includes(t.team)).map((t) => `${t.team} ${t.oldScore}→${t.newScore}`).join("  "));

// ④ 确认。
const ap = await post("/api/admin/elo/reflow/apply", {
  tournamentId: tid, label: "e2e 第一版", files, orders: manifest.orders, dqTeams: [], mode: "reflow",
});
console.log("apply err:", ((ap.j.data ?? ap.j).error ?? {}).message ?? "");
const av = ap.j.data?.version;
console.log("apply:", ap.status, "| version:", av?.id?.slice(0, 8), "| status:", av?.status, "| elo diff:", (ap.j.data?.preview?.elo ?? []).length);

// ⑤ 幂等：同批重提交。
const again = await post("/api/admin/elo/reflow/apply", {
  tournamentId: tid, label: "e2e 第一版", files, orders: manifest.orders, dqTeams: [], mode: "reflow",
});
const av2 = again.j.data?.version;
console.log("idempotent:", again.status, "| same version:", av?.id === av2?.id);

// ⑥ 回滚。
const rb = await post("/api/admin/elo/reflow/rollback", { versionId: av?.id });
console.log("rollback:", rb.status, (rb.j.data ?? rb.j).error?.message ?? "");
const vs = await get(`/api/admin/elo/reflow/versions?tournamentId=${tid}`);
console.log("versions:", (vs.j.data?.items ?? []).map((v) => v.status).join(","));

// ⑦ 回滚后 ELO 回赛前：拿一个绑定账号看分。
console.log("tid=" + tid);