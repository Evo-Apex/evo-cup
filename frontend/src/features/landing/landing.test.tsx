import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import type { LandingView } from "@/lib/types";

import { DraftProgress } from "./DraftProgress";
import { LandingBoard } from "./LandingBoard";
import { DEFAULT_LANDING, LandingSettingField, landingChanges, landingError, landingSettingOf, landingSettingsOpen, type LandingSetting } from "./LandingSettingField";
import { pickRequest } from "./meta";

const maps = ["worlds-edge", "storm-point", "edistrict"];
const draft: LandingSetting = { ...DEFAULT_LANDING, landingMode: "draft", landingMaps: maps, landingSeconds: 40 };
const field = (value: LandingSetting, locked = false) => renderToStaticMarkup(
  <LandingSettingField id="test" value={value} locked={locked} onChange={() => { throw new Error("不能在渲染时改设置"); }} />,
);

describe("赛事选点设置", () => {
  it("保留原蛇形默认、ELO 顺位和既有时限，旧值没有变化时不提交补丁", () => {
    expect(landingSettingOf()).toEqual(DEFAULT_LANDING);
    expect(DEFAULT_LANDING.landingOrder).toBe("snake");
    for (const landingSeconds of [30, 60, 90]) {
      const prior: LandingSetting = { ...draft, landingOrder: "elo", landingSeconds };
      expect(landingChanges(prior, landingSettingOf(prior))).toEqual({});
      expect(landingChanges(prior, { ...prior, landingSeconds: 40 })).toEqual({ landingSeconds: 40 });
    }
    const html = field({ ...draft, landingOrder: "elo" }, true);
    expect(html).toMatch(/<fieldset[^>]*disabled/);
    expect(html).toMatch(/<option value="elo" selected=""/);
    expect(html).toContain("平均 ELO 从高到低");
    expect(html).not.toContain("第二轮倒序");
  });

  it("四种顺位和四档时限均可见，40 秒按队数和图数计算", () => {
    const html = field({ ...draft, landingOrder: "straight", landingLead: 30 });
    for (const value of ["straight", "snake", "balanced", "elo", 30, 40, 60, 90]) {
      expect(html).toContain(`<option value="${value}"`);
    }
    expect(html).toContain("首轮抽签一次");
    expect(html).toContain("最多约 40 分钟");
    expect(html).toContain("建议提前开始");
    expect(html).toContain("累计轮空 3 次");
  });

  it("仅三张不同地图可选均衡，替换地图期间明确提示，不能静默改掉原顺位", () => {
    const balanced: LandingSetting = { ...draft, landingOrder: "balanced" };
    expect(landingError(balanced)).toBeNull();
    expect(field(balanced)).toContain("各队三轮顺位之和相差不超过 1");
    expect(field(balanced)).not.toMatch(/<option value="balanced"[^>]*disabled/);
    for (const landingMaps of [[], maps.slice(0, 2), [...maps, "olympus"], [maps[0], maps[1], maps[0]]]) {
      const changed = { ...balanced, landingMaps };
      expect(landingError(changed)).toContain("3 张不同的地图");
      const html = field(changed);
      expect(html).toMatch(/<option value="balanced"[^>]*disabled/);
      expect(html).toContain("改用蛇形选点");
      expect(landingChanges(balanced, changed)).toEqual({ landingMaps });
    }
  });

  it("临时切到跳伞或随机跳点时，保留的均衡顺位不影响保存", () => {
    const balanced: LandingSetting = { ...draft, landingOrder: "balanced", landingMaps: [maps[0]] };
    for (const landingMode of ["ship", "random"] as const) {
      const changed = landingSettingOf({ ...balanced, landingMode });
      expect(landingChanges(balanced, changed)).toEqual({ landingMode });
      expect(landingError(changed)).toBeNull();
      expect(field(changed)).not.toContain("改用蛇形选点");
    }
  });
});

describe("报名截止和开选时间", () => {
  const startsAt = "2026-08-08T20:00";
  const event = { status: "registering", startsAt } as const;
  const time = (hhmm: string) => Date.parse("2026-08-08T" + hhmm);
  const preview = (deadline: string, teams = 20) => renderToStaticMarkup(
    <LandingSettingField
      id="schedule"
      value={draft}
      startsAt={startsAt}
      registrationDeadline={deadline}
      teams={teams}
      onChange={() => { throw new Error("预览时不应改动表单"); }}
    />,
  );

  it("未设截止时间默认提前三小时，单独设置后可延后或提前锁定", () => {
    expect(landingSettingsOpen(event, time("16:59"))).toBe(true);
    expect(landingSettingsOpen(event, time("17:00"))).toBe(false);
    const late = { ...event, registrationDeadline: "2026-08-08T19:30" };
    expect(landingSettingsOpen(late, time("19:29"))).toBe(true);
    expect(landingSettingsOpen(late, time("19:30"))).toBe(false);
    expect(landingSettingsOpen({ ...event, registrationClosesAt: "2026-08-08T16:00" }, time("16:01"))).toBe(false);
    expect(landingSettingsOpen({ ...event, status: "draft" }, time("19:59"))).toBe(true);
    expect(landingSettingsOpen({ ...event, status: "checkin" }, time("16:00"))).toBe(false);
  });

  it("报名先截止时按计划开选，截止较晚时只按剩余可用时长和当前队数预警", () => {
    for (const deadline of ["", "2026-08-08T18:30"]) {
      expect(preview(deadline)).toContain("19:00 开选，可用 50 分钟");
    }
    const late = preview("2026-08-08T19:30");
    expect(late).toContain("19:30 开选，可用 20 分钟");
    expect(late).toContain("开赛前 10 分钟截止选点");
    expect(late).toContain("建议提前截止报名");
    const exact = preview("2026-08-08T19:30", 10);
    expect(exact).toContain("按 10 支队、3 轮计算，常规选点最多约 20 分钟");
    expect(exact).not.toContain("建议提前");
    expect(preview("", NaN)).not.toContain("NaN");
  });

  it("报名截止与选点截止重叠时提示没有手选时间", () => {
    for (const deadline of ["2026-08-08T19:50", "2026-08-08T19:56"]) {
      const html = preview(deadline);
      expect(html).toContain("没有手选时间");
      expect(html).not.toContain("可用 -");
      expect(html).not.toContain("缩短每队时限");
    }
  });
});

function board(overrides: Partial<LandingView> = {}): LandingView {
  return {
    mode: "draft", phase: "picking", order: "balanced", seconds: 40,
    drawAt: "2026-01-01T01:00:00Z", startAt: "2026-01-01T02:00:00Z", now: "2026-01-01T02:00:10Z",
    maps: maps.map((id) => ({
      id, name: id, spots: [{ id: "hill", name: "山顶", x: 20, y: 24 }, { id: "sea", name: "海岸", x: 70, y: 60 }],
    })),
    teams: ["a", "b", "c"].map((teamId) => ({
      teamId, name: "队伍" + teamId, tag: "", logoUrl: "", away: false,
      picks: teamId === "a" ? { [maps[0]]: "sea" } : {}, random: [],
    })),
    rounds: [["a", "b", "c"], ["c", "a", "b"], ["b", "c", "a"]],
    current: "b", turnEnds: "2026-01-01T02:00:40Z", makeup: false, upcoming: ["c", "c", "a", "b"],
    myTeamId: "a", canPick: false, canManage: false, canReturn: false, ...overrides,
  };
}

describe("选手页顺位和进度", () => {
  it("初始顺位使用服务端的每轮结果，待选顺序保留重复队伍和补选", () => {
    const html = renderToStaticMarkup(<DraftProgress view={board()} />);
    expect(html).toContain("本队 · 队伍a");
    expect(html).toContain("已选 1 / 3 张图");
    expect(html).toContain("首轮第 1 位 · 第 2 轮第 2 位 · 第 3 轮第 3 位");
    expect(html).toContain("队伍c → 队伍c → 队伍a");
    expect(html).toContain("本队待选第 3 位");
    expect(html).toContain("开赛前 10 分钟");
  });

  it("旧版响应没有 rounds 时只显示首轮顺位", () => {
    const view = board({ rounds: undefined, phase: "scheduled", order: "straight", upcoming: [] });
    const html = renderToStaticMarkup(<DraftProgress view={view} />);
    expect(html).toContain("首轮第 1 位");
    expect(html).not.toContain("第 2 轮第");
    expect(html).toContain("队伍a → 队伍b → 队伍c");
  });

  it("轮到最后一队时不将首轮顺序当成待选队列", () => {
    const html = renderToStaticMarkup(<DraftProgress view={board({ upcoming: [] })} />);
    expect(html).toContain("暂无后续队伍");
    expect(html).not.toContain("本队待选第");
    expect(html).not.toContain("队伍a → 队伍b");
  });

  it("匿名页不使用旧共享缓存和其他账号的队长、管理员权限，仍能查看落点", () => {
    const client = new QueryClient();
    const manager = board({ canManage: true, canPick: true });
    client.setQueryData(["landing", "cup"], manager);
    client.setQueryData(["landing", "cup", "other"], manager);
    client.setQueryData(["landing", "cup", ""], board({ myTeamId: "", order: "elo" }));
    const html = renderToStaticMarkup(
      <QueryClientProvider client={client}><MemoryRouter><LandingBoard tournamentId="cup" /></MemoryRouter></QueryClientProvider>,
    );
    client.clear();
    expect(html).toContain("ELO 顺位");
    expect(html).toContain("按首轮顺位排列");
    expect(html).toContain("海岸");
    expect(html).not.toContain("本队 · 队伍a");
    expect(html).not.toContain("重新抽签");
    expect(html).not.toContain("重排 ELO 顺位");
    expect(html).not.toContain("主办代选");
  });
});

describe("选点确认", () => {
  const view = board({ canPick: true, myTeamId: "b" });
  const choice = { map: maps[0], team: "b", spot: "hill", ends: view.turnEnds };
  it("普通队长保留原协议，管理员代选附加队伍与截止时间", () => {
    expect(pickRequest(view, maps[0], choice)).toEqual({ map: maps[0], spot: "hill" });
    expect(pickRequest({ ...view, canManage: true, myTeamId: "" }, maps[0], choice)).toEqual({
      map: maps[0], spot: "hill", expectedTeam: "b", turnEnds: view.turnEnds,
    });
  });
  it("换队、同队新轮次、换图、权限变化和已被占用的点都不能沿用上次提交", () => {
    for (const changed of [{ current: "c" }, { turnEnds: "2026-01-01T02:01:20Z" }, { canPick: false }, { turnEnds: null }]) {
      expect(pickRequest({ ...view, ...changed }, maps[0], choice)).toBeUndefined();
    }
    expect(pickRequest(view, maps[1], choice)).toBeUndefined();
    expect(pickRequest(view, maps[0], { ...choice, spot: "sea" })).toBeUndefined();
    expect(pickRequest(view, maps[0], { ...choice, spot: "unknown" })).toBeUndefined();
  });
});
