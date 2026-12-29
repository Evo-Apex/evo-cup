import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { RosterEditor } from "./RosterEditor";
import { currentSpot, fillMissing, moveTeam, pickSpot, previewSync, rosterIssues, slotNumbers } from "./roster";
import type { ApexMap, ApexSlot, RosterTeam } from "./types";

const day: ApexMap = {
  id: "edistrict",
  name: "电力区 · 白天",
  playlist: "district_new_spawn_pm",
  spots: slotNumbers.map((number) => ({
    id: "spot-" + number,
    name: "点位" + number,
    en: "Spot " + number,
    number,
    x: number,
    y: number,
  })),
};
const night: ApexMap = { ...day, name: "电力区 · 黑夜", playlist: "district_night_new_spawn_pm" };

function team(slot: number, spot?: number): ApexSlot {
  return {
    teamId: "team-" + slot,
    slot,
    name: "队" + slot,
    spots: spot ? { [day.playlist]: "spot-" + spot } : {},
  };
}

function site(slot: number, spot: number): RosterTeam {
  return { teamId: team(slot).teamId, name: "报名" + slot, tag: "", picks: { [day.id]: "spot-" + spot } };
}

describe("固定队位", () => {
  it("互换只改队号，空位不压缩，推送短名和多个模式的落点跟随报名队伍", () => {
    const slots = [team(13, 2), team(5, 7), team(20)];
    slots[0].spots[night.playlist] = "spot-5";
    const before = structuredClone(slots);
    const swapped = moveTeam(slots, "team-13", 5);
    expect(swapped).toEqual([{ ...before[0], slot: 5 }, { ...before[1], slot: 13 }, before[2]]);
    expect(moveTeam(swapped, "team-5", 1)).toEqual([swapped[0], { ...before[1], slot: 1 }, before[2]]);
    expect(slots).toEqual(before);
    for (const invalid of [0, 1.5, 21]) expect(moveTeam(slots, "team-5", invalid)).toBe(slots);
    expect(moveTeam(slots, "absent", 2)).toBe(slots);
  });

  it("短名按字符计数，提示无效字符、重复短名及冲突队号", () => {
    const slots = [
      { ...team(2), name: " ＡＢ " },
      { ...team(8), name: "ab" },
    ];
    expect(rosterIssues(slots, day)).toContain("第 2 队短名与第 8 队重复");
    for (const name of [" ", "a\u200bb", "换\n行", "甲".repeat(17)]) {
      expect(rosterIssues([{ ...team(1), name }], day)[0]).toContain("1–16");
    }
    expect(rosterIssues([{ ...team(1), name: "𠀀".repeat(16) }], day)).toEqual([]);
    expect(rosterIssues([team(2), { ...team(4), slot: 2 }], day)[0]).toContain("队号");
  });
});

describe("按模式选点", () => {
  it("单队只能选本图空点，清空不影响电力区另一时段", () => {
    const slots = [team(5, 1), team(19, 2)];
    const id = slots[0].teamId;
    expect(pickSpot(slots, day, id, "spot-2")).toBe(slots);
    expect(pickSpot(slots, day, id, "other-map")).toBe(slots);
    const edited = pickSpot(slots, night, id, "spot-2");
    expect(edited[0].spots).toEqual({ [night.playlist]: "spot-2", [day.playlist]: "spot-1" });
    expect(pickSpot(edited, day, id, "")[0].spots).toEqual({ [night.playlist]: "spot-2" });
    expect(slots[0]).toEqual(team(5, 1));
  });

  it("随机只补空缺，不动手选、不生成额外队伍、不重复分配", () => {
    const slots = [team(1), team(5, 1), team(19)];
    const filled = fillMissing(slots, day, () => 0);
    expect(filled).toEqual([team(1, 2), team(5, 1), team(19, 3)]);
    expect(fillMissing(filled, day)).toEqual(filled);
    expect(fillMissing([], day)).toEqual([]);
    const full = fillMissing(
      slotNumbers.map((n) => team(n)),
      day,
    );
    expect(new Set(full.map((t) => currentSpot(t, day)))).toEqual(new Set(day.spots.map((s) => s.id)));
    const few = fillMissing(slots, { ...day, spots: day.spots.slice(0, 2) });
    expect(few).toEqual([team(1, 2), team(5, 1), team(19)]);
  });

  it("同步只预览有站内选点的正选队，允许两队对调，不覆盖另一模式", () => {
    const slots = [team(8, 2), team(1, 4), team(17, 1)];
    const roster = [site(1, 2), site(8, 4), site(2, 1)];
    const plan = previewSync(slots, roster, day);
    expect(plan.error).toBe("");
    expect(plan.changes.map((c) => c.slot)).toEqual([1, 8]);
    expect(plan.next).toEqual([team(8, 4), team(1, 2), team(17, 1)]);
    expect(previewSync(plan.next, roster, day).changes).toEqual([]);
    const other = previewSync(slots, roster, night);
    expect(other.next[0].spots).toEqual({ [day.playlist]: "spot-2", [night.playlist]: "spot-4" });
    expect(slots).toEqual([team(8, 2), team(1, 4), team(17, 1)]);
  });

  it("同步时拦截与保留手选冲突、站内重复及未知点位", () => {
    const slots = [team(2, 8), team(17, 1)];
    expect(previewSync(slots, [site(17, 8)], day).error).toContain("重复");
    expect(previewSync(slots, [site(2, 4), site(17, 4)], day).error).toContain("重复");
    expect(previewSync(slots, [site(17, 25)], day).error).toContain("不属于本图");
    expect(rosterIssues([team(2, 2), team(3, 2)], night)).toEqual([]);
    expect(rosterIssues([team(2, 2), team(3, 2)], day)[0]).toContain("落点与第 3 队重复");
  });
});

describe("队号与落点面板", () => {
  const render = (slots: ApexSlot[], map: ApexMap) =>
    renderToStaticMarkup(
      createElement(RosterEditor, {
        slots,
        map,
        roster: [],
        disabled: true,
        onChange: () => {
          throw new Error("只读面板不应改动草稿");
        },
      }),
    );

  it("只读时保留空位、队号和当前地图的实际选择，隐藏其他模式的选择", () => {
    const slots = [team(18, 1), team(4, 7)];
    const page = render(slots, day);
    expect(page.match(/>空位</g)).toHaveLength(18);
    expect(page).toContain("已选 2 / 2 队");
    expect(page).toContain("7 · 点位7 / Spot 7");
    expect(page).toContain("第 18 队推送短名");
    expect(page.match(/<input[^>]*disabled/g)).toHaveLength(2);
    expect(page.match(/<button[^>]*aria-pressed=[^>]*disabled/g)).toHaveLength(20);
    const other = render(slots, night);
    expect(other).toContain("电力区 · 黑夜落点图");
    expect(other).toContain("/assets/maps/real/edistrict.webp");
    expect(other).toContain("已选 0 / 2 队");
  });

  it("没有正选队伍时不展示分配操作", () => {
    const page = render([], day);
    expect(page).toContain("暂无正选队伍");
    expect(page).not.toContain("随机补齐");
  });
});
