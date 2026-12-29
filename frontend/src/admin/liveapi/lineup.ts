import type { ApexMap, EventData, LiveIndex, Plan, Room } from "./types";
import { currentSpot, rosterIssues } from "./roster";

export function siteMaps(data: EventData, maps: ApexMap[]) {
  return (data.landing?.maps ?? []).flatMap((id) => maps.filter((m) => m.id === id));
}

export function sitePlan(data: EventData): Plan | undefined {
  const landing = data.landing;
  if (
    landing?.mode !== "draft" ||
    !landing.done ||
    !landing.slots?.length ||
    landing.slots.length !== data.roster.length
  )
    return;
  return { ...data.plan, source: data.source, slots: landing.slots };
}

export function siteMismatch(data: EventData, plan: Plan, map: ApexMap) {
  const byId = new Map(data.roster.map((t) => [t.teamId, t.picks[map.id]]));
  return (
    plan.slots.length !== data.roster.length ||
    plan.slots.some((t) => !byId.get(t.teamId) || currentSpot(t, map) !== byId.get(t.teamId))
  );
}

// 按服务端给的固定队号对照。只比较本次应同步的队伍，不要求无关空位清空。
export function matchingSlots(plan: Plan, map: ApexMap, room?: Room) {
  if (!room || room.settings.playlistName !== map.playlist) return 0;
  return plan.slots.filter((t) => {
    const observed = room.teams.find((r) => r.id === t.slot + 1);
    return (
      observed?.name === t.name &&
      observed.spawnPoint === map.spots.find((s) => s.id === currentSpot(t, map))?.number
    );
  }).length;
}

// 手动切图可能留下上一张图的编号。未关联的空队不在本次操作范围内。
export function staleSpawns(plan: Plan, map: ApexMap, room?: Room) {
  if (!room || room.settings.playlistName !== map.playlist) return [];
  const linked = new Set(plan.slots.map((s) => s.slot + 1));
  return room.teams.filter(
    (t) => linked.has(t.id) && t.spawnPoint > 0 && !map.spots.some((s) => s.number === t.spawnPoint),
  );
}

export function staleWarning(plan: Plan, map: ApexMap, room?: Room) {
  const stale = staleSpawns(plan, map, room);
  if (!stale.length) return "";
  const entries = stale.map((t) => "第 " + (t.id - 1) + " 队原编号 " + t.spawnPoint);
  return entries.join("、") + " 超出本图范围。替换后本次推送无法一键还原。";
}

export function lineupProblem(
  data: EventData,
  plan: Plan,
  map: ApexMap | undefined,
  mode: LiveIndex["mode"],
  dirty: boolean,
  room?: Room,
) {
  const { landing, roster } = data;
  if (data.status === "cancelled" || data.status === "finished") return "赛事已结束或取消。";
  if (landing?.mode !== "draft") return "本场未启用队长选点。请在赛事设置中选择「选点」。";
  if (!roster.length) return "等待审核通过的正选队伍。";
  if (roster.length > 20) return "正选超过 20 队，请先核对参赛名单。";
  if (!landing.done) return "队长选点尚未结束。选完后读取站内结果，再核对队号。";
  if (!map || !landing.maps?.includes(map.id)) return "未找到本场支持的 ALGS 地图。";
  if (plan.source !== data.source || siteMismatch(data, plan, map))
    return "已保存的配置与站内选点不一致，请重新读取并保存。";
  if (dirty) return "有未保存的修改，请先保存配置。";
  if (!plan.revision) return "请读取站内选点，核对每支队伍的房间队号并保存。";
  if (mode === "off" || mode === "read") return mode === "off" ? "服务器未启用游戏连接。" : "当前仅可读取房间。";
  if (!room) return "请在游戏中进入 ALGS 大厅，在这里绑定本场并读取大厅。";
  if (room.settings.playlistName !== map.playlist)
    return "预览地图与游戏大厅不一致。请核对地图，切图后重新读取大厅。";
  if (mode === "test" && (room.players !== 1 || room.observers !== 1 || room.teams.some((t) => t.players)))
    return "单人测试仅允许管理员独自在观察者席。";
  const orphan = room.teams.find((t) => t.players > 0 && !plan.slots.some((s) => s.slot === t.id - 1));
  if (orphan) return "第 " + (orphan.id - 1) + " 队有玩家但没有对应正选，请核对队号。";
  return rosterIssues(plan.slots, map)[0] || "";
}

export function siteReviewKey(data: EventData) {
  return JSON.stringify([
    data.id,
    data.status,
    data.source,
    data.plan.revision,
    data.landing?.done,
    data.landing?.maps,
  ]);
}
