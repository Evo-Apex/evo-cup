import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import type { ProCandidate } from "@/lib/types";
import { readElo } from "./elo";
import { ProMatchCard } from "./ProMatchCard";

const data = { username: "Example", avatarUrl: "", elo: readElo(null) };
const first: ProCandidate = {
  athlete: 12,
  name: "First",
  tag: "EX",
  city: "PARIS",
  games: 20,
  score: 95.16,
  values: [510, 25, 1, 1, 50],
  yours: [0.4, 0.4, 0.3, 0.3, 0.5],
  percentiles: [0.4, 0.4, 0.3, 0.3, 0.4],
  hasPortrait: true,
};

function mini(games: number, hasPortrait: boolean) {
  const candidates = [{ ...first, hasPortrait }, { ...first, athlete: 13, name: "Second" }];
  return renderToStaticMarkup(
    <ProMatchCard data={data} match={{ games, values: first.values, candidates }} />,
  );
}

describe("职业模板小卡", () => {
  it("收起时只加载第一名，18 局起正常显示分数", () => {
    const html = mini(18, true);
    expect(html).toContain("First，相似度 95.2%");
    expect(html).toContain("/api/pro-cards/paris.webp");
    expect(html).toContain("/api/pro-cards/12.webp");
    expect(html).not.toContain("Second");
    expect(html).not.toContain("/api/pro-cards/13.webp");
  });

  it("局数不足时标明试算，未安装头像时不发头像请求", () => {
    const html = mini(17, false);
    expect(html).toContain("试算相似度");
    expect(html).not.toContain("/api/pro-cards/12.webp");
  });
});
