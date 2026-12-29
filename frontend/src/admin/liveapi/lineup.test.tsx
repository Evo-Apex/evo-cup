import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import {
  lineupProblem,
  matchingSlots,
  siteMaps,
  siteMismatch,
  sitePlan,
  siteReviewKey,
  staleWarning,
} from "./lineup";
import { SiteLineup } from "./SiteLineup";
import type { ApexMap, EventData, LiveIndex, Room } from "./types";

const spot = (id: string, number: number) => ({ id, number, name: id, en: id, x: 10, y: 10 });
const maps: ApexMap[] = [
  { id: "storm-point", name: "风暴点", playlist: "storm", spots: [spot("checkpoint", 1), spot("mill", 5)] },
  { id: "edistrict", name: "电力区 · 白天", playlist: "day", spots: [spot("resort", 1), spot("lotus", 2)] },
  { id: "edistrict", name: "电力区 · 黑夜", playlist: "night", spots: [spot("resort", 1), spot("lotus", 2)] },
];
const index: LiveIndex = { maps, mode: "lineup", origin: "", psk: false, events: [], legends: [] };

function setup() {
  const slots = [
    { teamId: "a", name: "甲队", slot: 1, spots: { storm: "checkpoint", day: "resort", night: "resort" } },
    { teamId: "b", name: "乙队", slot: 20, spots: { storm: "mill", day: "lotus", night: "lotus" } },
  ];
  const roster = slots.map((s) => ({
    teamId: s.teamId,
    name: s.name,
    tag: "",
    picks: { "storm-point": s.spots.storm, edistrict: s.spots.day },
  }));
  const plan = {
    slots,
    source: "reviewed",
    revision: 1,
    rounds: [{ playlist: "storm", manual: false, bans: [], reason: "" }],
  };
  const data: EventData = {
    id: "cup",
    title: "演练",
    status: "checkin",
    format: "points",
    total: 1,
    threshold: 0,
    next: 5,
    roster,
    plan,
    source: plan.source,
    reports: [],
    suggested: slots,
    landing: { mode: "draft", order: "straight", maps: ["edistrict", "storm-point"], done: true, slots },
  };
  const room: Room = {
    players: 7,
    observers: 1,
    legends: [],
    settings: {
      playlistName: "night",
      selfAssign: false,
      teamRename: false,
      adminChat: true,
      aimAssist: true,
      anonMode: false,
    },
    teams: [
      { id: 21, players: 3, name: "乙队", spawnPoint: 2 },
      { id: 2, players: 3, name: "甲队", spawnPoint: 1 },
      { id: 6, players: 0, name: "其他空位", spawnPoint: 5 },
    ],
  };
  return { plan, data, room };
}

describe("读取并推送站内选点", () => {
  it("仅在本次推送会覆盖越界旧编号时提示无法还原", () => {
    const { plan, room } = setup();
    expect(staleWarning(plan, maps[2], room)).toBe("");
    room.teams[0].spawnPoint = 23;
    expect(staleWarning(plan, maps[2], room)).toContain("第 20 队原编号 23");
    expect(staleWarning(plan, maps[2], room)).toContain("无法一键还原");
    expect(staleWarning(plan, maps[2], room)).not.toContain("第 5 队");
    expect(staleWarning(plan, maps[1], room)).toBe("");
  });
  it("以实际地图和游戏队号核对，电力区昼夜共用选点，不依赖站内总局数或 BP", () => {
    const { data, plan, room } = setup();
    expect(siteMaps(data, maps).map((m) => m.playlist)).toEqual(["day", "night", "storm"]);
    expect(lineupProblem(data, plan, maps[2], "lineup", false, room)).toBe("");
    expect(lineupProblem(data, plan, maps[1], "lineup", false, room)).toContain("不一致");
    expect(matchingSlots(plan, maps[2], room)).toBe(2);
    room.teams[0].name = "其他";
    expect(matchingSlots(plan, maps[2], room)).toBe(1);
    expect(matchingSlots(plan, maps[1], room)).toBe(0);
  });
  it("拒绝在站内尚未选完、旧版本、修改未保存和房内有未分配参赛队时推送", () => {
    const { data, plan, room } = setup();
    const why = () => lineupProblem(data, plan, maps[2], "lineup", false, room);
    expect(lineupProblem(data, plan, maps[2], "test", false, room)).toContain("单人");
    expect(lineupProblem(data, plan, maps[2], "read", false, room)).toContain("仅可读取");
    expect(lineupProblem(data, plan, maps[2], "lineup", true, room)).toContain("未保存");
    room.teams[2].players = 1;
    expect(why()).toContain("第 5 队");
    room.teams[2].players = 0;
    const key = siteReviewKey(data);
    plan.revision = 0;
    expect(why()).toContain("保存");
    expect(siteReviewKey(data)).not.toBe(key);
    plan.revision = 1;
    data.source = "stale";
    expect(why()).toContain("不一致");
    data.landing!.done = false;
    expect(sitePlan(data)).toBeUndefined();
    expect(why()).toContain("尚未结束");
  });
  it("只用站内结果预览，手动覆盖或缺失不能作为已确认选点", () => {
    const { data, plan } = setup();
    const edited = structuredClone(plan);
    edited.slots[0].spots.night = "lotus";
    expect(siteMismatch(data, edited, maps[2])).toBe(true);
    expect(siteMismatch(data, edited, maps[1])).toBe(false);
    const incoming = sitePlan({ ...data, plan: edited, source: "new" });
    expect(incoming?.slots[0].spots.night).toBe("resort");
    expect(incoming?.source).toBe("new");
    expect(edited.slots[0].spots.night).toBe("lotus");
    data.roster[0].picks.edistrict = "";
    expect(siteMismatch(data, plan, maps[2])).toBe(true);
  });
  it("多人同步入口展示站内进度和读回结果，不提供切图、禁用、聊天操作", () => {
    const { plan, data, room } = setup();
    const element = (reason: string) =>
      renderToStaticMarkup(
        <SiteLineup
          data={data}
          plan={plan}
          active={maps[2]}
          maps={maps}
          index={index}
          room={room}
          dirty={false}
          busy={false}
          reason={reason}
          setMap={() => {}}
          load={async () => data}
          accept={() => {}}
          push={() => {}}
        />,
      );
    const content = element("");
    for (const text of [
      "读取站内选点",
      "推送队名与落点",
      "读回一致 2/2 队",
      "电力区 · 黑夜",
      "/tournaments/cup#landing",
    ])
      expect(content).toContain(text);
    expect(content).not.toMatch(/应用本局配置|公告禁用|只推禁用|\sdisabled=/);
    expect(element("名单错误")).toMatch(/\sdisabled=/);
  });
});
