// 波 P116：qr-target 纯函数单测——预设拼装 / 自定义 URL 白名单 / utm 追加。
import { describe, expect, it } from "vitest";
import { QR_PRESETS, buildQrTarget, logoAreaRatio, LOGO_AREA_LIMIT } from "./qr-target";

const BASE = "https://evo.apexcup.xyz";

describe("buildQrTarget 预设拼装", () => {
  it("每个静态预设 = base + path", () => {
    for (const p of QR_PRESETS) {
      if (p.key === "tournament") continue;
      expect(buildQrTarget({ preset: p.key, base: BASE })).toEqual({ url: BASE + p.path });
    }
  });

  it("赛事详情拼 slug", () => {
    expect(buildQrTarget({ preset: "tournament", slug: "evo-3-2662", base: BASE })).toEqual({
      url: "https://evo.apexcup.xyz/tournaments/evo-3-2662",
    });
  });

  it("赛事详情没 slug 报「先选一场赛事」", () => {
    expect(buildQrTarget({ preset: "tournament", base: BASE })).toEqual({
      url: null,
      error: "先选一场赛事",
    });
  });

  it("base 末尾斜杠容错", () => {
    expect(buildQrTarget({ preset: "home", base: BASE + "/" })).toEqual({ url: BASE + "/" });
  });

  it("反馈页 / 组队页在地图里（爸爸点名的两个）", () => {
    const keys = QR_PRESETS.map((p) => p.key);
    expect(keys).toContain("feedback");
    expect(keys).toContain("teams");
    expect(buildQrTarget({ preset: "feedback", base: BASE })).toEqual({ url: BASE + "/feedback" });
    expect(buildQrTarget({ preset: "teams", base: BASE })).toEqual({ url: BASE + "/teams" });
  });
});

describe("buildQrTarget 自定义 URL 白名单", () => {
  it("http(s) 绝对地址原样通过", () => {
    expect(buildQrTarget({ preset: "custom", custom: "https://example.com/x?a=1", base: BASE }).url)
      .toBe("https://example.com/x?a=1");
    expect(buildQrTarget({ preset: "custom", custom: "http://localhost:5173/t", base: BASE }).url)
      .toBe("http://localhost:5173/t");
  });

  it("/ 开头走站内路径", () => {
    expect(buildQrTarget({ preset: "custom", custom: "/news/hello", base: BASE }).url)
      .toBe(BASE + "/news/hello");
  });

  it("javascript: / data: / 裸主机名全部挡下", () => {
    for (const bad of ["javascript:alert(1)", "data:text/html,<script>", "example.com/x", " Evo 常规赛 "]) {
      const r = buildQrTarget({ preset: "custom", custom: bad, base: BASE });
      expect(r.url).toBeNull();
      expect(r.error).toMatch(/http|基地址/);
    }
  });

  it("空 custom 提示填写", () => {
    expect(buildQrTarget({ preset: "custom", custom: "   ", base: BASE })).toEqual({
      url: null,
      error: "填一个 URL，或换回预设页面",
    });
  });
});

describe("buildQrTarget utm", () => {
  it("开关打开：source/medium/campaign 三件套", () => {
    const r = buildQrTarget({ preset: "tournament", slug: "evo-3-2662", base: BASE, utm: true });
    const u = new URL(r.url!);
    expect(u.searchParams.get("utm_source")).toBe("qr");
    expect(u.searchParams.get("utm_medium")).toBe("scan");
    expect(u.searchParams.get("utm_campaign")).toBe("evo-3-2662");
  });

  it("campaign 显式值优先于 slug", () => {
    const r = buildQrTarget({ preset: "tournament", slug: "evo-3-2662", base: BASE, utm: true, campaign: "易拉宝 #2" });
    expect(new URL(r.url!).searchParams.get("utm_campaign")).toBe("易拉宝 #2");
  });

  it("无 slug 的预设 campaign 落预设 key", () => {
    const r = buildQrTarget({ preset: "feedback", base: BASE, utm: true });
    expect(new URL(r.url!).searchParams.get("utm_campaign")).toBe("feedback");
  });

  it("已有 utm_source 的自定义 URL 不覆盖", () => {
    const r = buildQrTarget({
      preset: "custom",
      custom: "https://example.com/x?utm_source=wechat",
      base: BASE,
      utm: true,
    });
    expect(new URL(r.url!).searchParams.get("utm_source")).toBe("wechat");
    expect(new URL(r.url!).searchParams.get("utm_medium")).toBe("scan");
  });

  it("开关关闭：光秃秃无参数", () => {
    expect(buildQrTarget({ preset: "home", base: BASE }).url).toBe(BASE + "/");
  });
});

describe("logo 面积比", () => {
  it("边长 18% → 面积 3.24%，22% 限内", () => {
    expect(logoAreaRatio(18)).toBeCloseTo(0.0324);
    expect(logoAreaRatio(18)).toBeLessThan(LOGO_AREA_LIMIT);
  });

  it("边长过半才破 22% 面积限（阈值告警用）", () => {
    expect(logoAreaRatio(47)).toBeGreaterThan(LOGO_AREA_LIMIT);
  });
});