import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { RosterEditor } from "./RosterEditor";
import type { ApexMap, ApexSlot, RosterTeam } from "./types";

const map: ApexMap = {
  id: "edistrict",
  name: "电力区",
  playlist: "night",
  spots: [
    { id: "a", name: "码头", en: "Pier", number: 2, x: 36, y: 12 },
    { id: "b", name: "旧城", en: "Old Town", number: 10, x: 48, y: 32 },
    { id: "c", name: "市场", en: "Market", number: 16, x: 60, y: 71 },
  ],
};
const slots: ApexSlot[] = [
  { teamId: "first", slot: 3, name: "A", spots: { night: "a", day: "c" } },
  { teamId: "second", slot: 17, name: "B", spots: { night: "b" } },
  { teamId: "last", slot: 20, name: "C", spots: {} },
];
const roster: RosterTeam[] = [
  { teamId: "first", name: "甲队", tag: "A", picks: { edistrict: "a" }, random: { edistrict: true } },
  { teamId: "second", name: "乙队", tag: "B", picks: { edistrict: "b" } },
  { teamId: "last", name: "丙队", tag: "C", picks: { edistrict: "c" }, random: { edistrict: true } },
];
function render(siteOnly?: boolean, disabled = false, rows = slots) {
  return renderToStaticMarkup(
    <RosterEditor
      map={map}
      roster={roster}
      slots={rows}
      siteOnly={siteOnly}
      disabled={disabled}
      onChange={() => {
        throw new Error("核对时不应改写配置");
      }}
    />,
  );
}

describe("裁判核对站内落点", () => {
  it("保留短名、队号和空位，落点依据待推送的本图配置显示，只有匹配站内随机结果才标记", () => {
    const page = render(true);
    expect(page).toContain("落点只读");
    expect(page).toContain("交换 乙队");
    expect(page.match(/>空位</g)).toHaveLength(17);
    expect(page.match(/<select[^>]*>/g)).toHaveLength(4);
    expect(page.match(/<input[^>]*推送短名/g)).toHaveLength(3);
    expect(page).not.toMatch(/<(?:input|select)[^>]*disabled/);
    expect(page).toContain("2 · 码头<span>系统分配</span>");
    expect(page).toContain("10 · 旧城</div>");
    expect(page).toContain("未选</div>");
    expect(page.match(/系统分配/g)).toHaveLength(1);
    expect(page).not.toMatch(/同步站内选点|随机补齐|清空本队落点|不分配|为第 \d+ 队 .+ 选点/);
    const prior = render(true, false, [{ ...slots[0], spots: { night: "c" } }]);
    expect(prior).toContain("16 · 市场</div>");
    expect(prior).not.toContain("系统分配");
  });

  it("锁定修改后仍可查看已分配落点对应的队伍，空点不可点", () => {
    const page = render(true, true);
    expect(page.match(/<input[^>]*disabled/g)).toHaveLength(3);
    expect(page.match(/<select[^>]*disabled/g)).toHaveLength(3);
    const markers = page.match(/<button[^>]*aria-label="[^"]*(?:查看队伍|未分配)"[^>]*>/g) ?? [];
    expect(markers).toHaveLength(3);
    expect(markers[0]).toContain('aria-pressed="true"');
    expect(markers[1]).toContain("第 17 队 乙队 · 查看队伍");
    expect(markers[1]).not.toContain("disabled");
    expect(markers[2]).toContain("disabled");
  });

  it("无效站内落点只提示核对，不引导裁判手动改点", () => {
    const page = render(true, false, [{ ...slots[0], spots: { night: "unknown" } }]);
    expect(page).toContain("无效落点");
    expect(page).toContain("请核对站内选点");
    expect(page).not.toMatch(/重选|重新选择|系统分配/);
  });

  it("默认模式仍可手选、清空、同步和补齐", () => {
    const page = render();
    for (const label of ["同步站内选点", "随机补齐", "清空本队落点", "不分配", "为第 3 队 甲队 选点"]) {
      expect(page).toContain(label);
    }
    expect(page.match(/<select[^>]*aria-label="第 \d+ 队落点"/g)).toHaveLength(3);
    expect(page).not.toContain("落点只读");
  });
});
