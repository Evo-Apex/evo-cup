import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { BanPanel } from "./BanPanel";
import type { ApexLegend, ApexRound, BanReport } from "./types";

const legends: ApexLegend[] = [
  { key: "pathfinder", name: "探路者", class: "游击", en: "Pathfinder" },
  { key: "ash", name: "艾许", class: "游击", en: "Ash" },
  { key: "mad_maggie", name: "疯玛吉", class: "突击", en: "Mad Maggie" },
  { key: "fuse", name: "暴雷", class: "突击", en: "Fuse" },
];
const auto: ApexRound = { playlist: "des_new_spawn_pm", manual: false, bans: [], reason: "" };
const manual: ApexRound = { ...auto, manual: true, bans: ["pathfinder"], reason: "裁判确认" };
const ready: BanReport = {
  canApply: true,
  warnings: [],
  bans: ["ash", "mad_maggie"],
  steps: [
    { game: 1, key: "pathfinder", count: 12, freed: "", reason: "本局选用队数最多" },
    { game: 2, key: "ash", count: 9, freed: "pathfinder", reason: "系列累计选用队数" },
    { game: 2, key: "mad_maggie", count: 9, freed: "", reason: "本局英雄伤害" },
  ],
};

function render(round: ApexRound, report?: BanReport, disabled = false) {
  return renderToStaticMarkup(
    <BanPanel
      legends={legends}
      game={3}
      round={round}
      report={report}
      disabled={disabled}
      onChange={() => {
        throw new Error("渲染时不能修改配置");
      }}
    />,
  );
}

describe("本局禁用配置", () => {
  it("自动结果与手动配置分离，逐步展示判据、解禁和补禁", () => {
    const page = render(auto, ready);
    expect(page).toContain("禁用 2 名");
    expect(page).toContain("第 2 局后");
    expect(page).toContain("9 队选用 · 系列累计选用队数");
    expect(page).toContain("解禁探路者");
    expect(page).toContain("补禁疯玛吉");
    expect(page).toContain("本局英雄伤害");
    expect(page).not.toContain("调整原因");
  });

  it("未返回、不完整或带告警的推演不能被误认为解除全部禁用", () => {
    const incomplete = { canApply: false, bans: null, warnings: null, steps: null, problem: "第 1 局缺少成绩" };
    const warning = { ...ready, canApply: false, warnings: ["第 2 局使用了禁用英雄"] };
    for (const report of [undefined, incomplete, warning]) {
      const page = render(auto, report);
      expect(page).toContain("自动禁用暂不可推送");
      expect(page).not.toContain("本局无禁用");
      expect(page).not.toContain("推送时替换房间整份名单");
    }
    expect(render(auto, incomplete)).toContain("第 1 局缺少成绩");
    expect(render(auto, warning)).toContain("第 2 局使用了禁用英雄");
  });

  it("空名单明确说明推送效果，并在手动模式提示必填原因", () => {
    const empty = render({ ...manual, reason: "", bans: [] });
    expect(empty).toContain("推送后将解除房间全部禁用");
    expect(empty).toContain("1 至 100 字");
    expect(render(auto, { ...ready, bans: [], steps: [] })).toContain("本局无禁用");
    expect(render({ ...manual, reason: "字".repeat(101) }, ready)).toContain("1 至 100 字");
  });

  it("手动选择按职业分组，保留本局名单，使用本地剪影，锁定时不能修改", () => {
    const page = render(manual, ready, true);
    expect(page).toContain("禁用 1 名");
    expect(page).toContain("清空本局禁用");
    expect(page).toContain("裁判确认");
    expect(page).toContain('aria-label="游击"');
    expect(page).toContain('aria-label="突击"');
    expect(page).toContain("/assets/legends/Pathfinder_Mobile_Icon.svg");
    expect(page).toContain("/assets/legends/Mad_Maggie_Icon.svg");
    expect(page.match(/<button[^>]*disabled/g)).toHaveLength(7);
    expect(page).toMatch(/<input[^>]*disabled/);
  });

  it("只剩最后一名可选英雄时禁止继续添加", () => {
    const page = render({ ...manual, bans: ["ash", "mad_maggie", "pathfinder"] }, ready);
    expect(page).toContain("至少保留一名可选英雄");
    expect(page).toMatch(/<button[^>]*title="Fuse"[^>]*disabled/);
  });
});
