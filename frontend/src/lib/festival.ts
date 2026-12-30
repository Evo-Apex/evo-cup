import { useState } from "react";

import { festivalPreviewForced, getSiteSettings } from "@/lib/siteSettings";
import { usePreferencesStore, type Skin } from "@/store/preferences";

/**
 * 新年主题（丁未羊年，波 P131）：素材清单 + 生效闸。
 *
 * 闸有两层：
 *  - 站点总闸 `festival.newYear`（后台设计设置下发，走 /api/public/settings，见 siteSettings）；
 *  - 皮肤闸只看 evo —— apex / ember 不挂装饰层，原样保留。
 * 闸门结果由 preferences 的 applyFestival() 落到 `<html data-festival="new-year">`，
 * CSS 装饰层（festival.css）只认这个属性；组件要渲染素材（灯笼 / 福印 / 首屏双人组）
 * 用 useNewYear() 拿同一个闸，两处永远同进同退。
 */

/** 新年主题的全部装饰素材（public/assets/festival/，WebP 带 alpha）。 */
export const FESTIVAL_ASSETS = {
  /** 喜羊羊气质的羊 + 灰太狼气质的狼双人组：首页首屏平面一。 */
  heroDuo: "/assets/festival/hero-duo.webp",
  /** 灯笼一对（带吊绳）：顶栏两侧装饰 + 开场幕布。 */
  lanternPair: "/assets/festival/lantern-pair.webp",
  /** 福字斗方印：开场幕布角落。 */
  fuSeal: "/assets/festival/fu-seal.webp",
  /** 羊头圆章：页脚羊年印章 + 顶栏字标角标。 */
  sheepBadge: "/assets/festival/sheep-badge.webp",
  /** 祥云横带：页脚平面一装饰。 */
  cloudBand: "/assets/festival/cloud-band.webp",
} as const;

/**
 * 组件侧 hook：订阅皮肤变化。
 * 站点设置在 main.tsx 首屏渲染前就 load 完，渲染期直读即可，不用再订阅；
 * 预览闸是会话级开关，挂载时读一次就够（改了刷新即生效）。
 */
export function useNewYear(): boolean {
  const skin = usePreferencesStore((state) => state.skin);
  const [preview] = useState(() => festivalPreviewForced());
  return skin === "evo" && (getSiteSettings().newYearEnabled || preview);
}

/** 纯函数版闸（非组件环境 / 测试用）：皮肤是 evo 且总闸或预览闸有一个开着。 */
export function isNewYearActive(skin: Skin): boolean {
  if (skin !== "evo") return false;
  return getSiteSettings().newYearEnabled || festivalPreviewForced();
}