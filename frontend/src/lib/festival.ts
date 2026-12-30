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
  /** 喜羊羊 × Wraith（P134 传家宝版）：Hope's Dusk 苦无 + 相位残影。首屏主角色。 */
  pleasantGoat: "/assets/festival/pleasant-goat.webp",
  /** 灰太狼 × Revenant（P134，Bloodhound 底子融合）：Dead Man's Curve 能量镰 + 背幡。 */
  bigBigWolf: "/assets/festival/big-big-wolf.webp",
  /** 单只灯笼（带吊环 + 中国结流苏）：顶栏两侧 + 灯笼串的挂件（P133 起串用五张单灯 HTML 排布）。 */
  lanternSingle: "/assets/festival/lantern-single.webp",
  /** 爆竹串：开场幕布右下角。 */
  firecrackers: "/assets/festival/firecrackers.webp",
  /** 红梅枝：首屏平面一左下角。 */
  plumBranch: "/assets/festival/plum-branch.webp",
  /** 羊头窗花（圆形剪纸）：首屏平面一右上角，慢速自转。 */
  papercutSheep: "/assets/festival/papercut-sheep.webp",
  /** 福字斗方印：开场幕布左下角。 */
  fuSeal: "/assets/festival/fu-seal.webp",
  /** 羊头圆章（金环红底）：页脚羊年印章 + 顶栏字标角标。 */
  sheepBadge: "/assets/festival/sheep-badge.webp",
  /** 祥云横带：页脚平面一装饰。 */
  cloudBand: "/assets/festival/cloud-band.webp",
  /** 沸羊羊 × Valkyrie（P134）：Suzaku 朱雀长枪 + VTOL 流翼。幕布传说阵容。 */
  legendBoilingGoat: "/assets/festival/legend-boiling-goat.webp",
  /** 懒羊羊 × Lifeline（P133）：玉符无人机。幕布传说阵容。 */
  legendLazyGoat: "/assets/festival/legend-lazy-goat.webp",
  /** 暖羊羊 × Gibraltar（P134 重生成）：War Club 战棍 + 祥云盾。幕布传说阵容。 */
  legendWarmGoat: "/assets/festival/legend-warm-goat.webp",
  /** 红太狼 × Loba（P134）：Garra de Alanza 折扇 + 金蝶。幕布传说阵容。 */
  legendRedWolf: "/assets/festival/legend-red-wolf.webp",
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