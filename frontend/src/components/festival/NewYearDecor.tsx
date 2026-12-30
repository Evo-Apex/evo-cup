import { useEffect, useRef } from "react";
import anime from "animejs";

import { FireworksCanvas } from "@/components/festival/FireworksCanvas";
import { FESTIVAL_ASSETS } from "@/lib/festival";

/**
 * 新年主题顶栏装饰层（波 P132 + P133/P135 重构 + P136 动效框架）：
 * 全页烟花 + 灯笼串 + 两侧单灯。
 *
 * P136 两改：
 *  1. 摆动交 anime.js——CSS keyframes ±8/9° 在 60px 的灯上只有几个 px
 *     位移，肉眼等于没动；anime 钟摆 ±12~15°，easeInOutSine 往返，
 *     每盏不同幅、不同周期、错相起摆。
 *  2. 烟花交 three.js（FireworksCanvas 重写）——火箭升空爆开 + 光迹拖尾。
 *  3. 金丝雀一行报全：build 戳 + 摆动引擎 + 烟花引擎 + 盏数。
 *
 * 只在 AppShell 里挂，且要「evo 皮肤 + 总闸开 + 不在杯赛页」三个条件同时成立。
 */

/** 四盏灯沿垂绳的挂点：left% / 顶偏移 / 宽 / 摆幅° / 周期 ms / 起摆延迟 ms。 */
const GARLAND = [
  { left: "6%", drop: 2, width: 54, amp: 12, dur: 2100, delay: 0 },
  { left: "34%", drop: 13, width: 66, amp: 15, dur: 1800, delay: 380 },
  { left: "66%", drop: 13, width: 66, amp: 15, dur: 1950, delay: 760 },
  { left: "94%", drop: 2, width: 54, amp: 12, dur: 2250, delay: 1140 },
] as const;

/** 吊线锚点（绳上坐标，viewBox 480 宽）。 */
const HANGS = [
  { x: 29, y: 12 },
  { x: 163, y: 27 },
  { x: 317, y: 27 },
  { x: 451, y: 12 },
];

/** 两侧单灯：窄屏只有 56/64px，±9° 摆起来还是小——P136.1 提到 ±12°。 */
const SIDE_LAMPS = [
  { sel: ".festival-lantern-left img", amp: 12, dur: 2400, delay: 190 },
  { sel: ".festival-lantern-right img", amp: 12, dur: 2200, delay: 570 },
] as const;

export function NewYearDecor() {
  const rootRef = useRef<HTMLDivElement>(null);

  // 诊断金丝雀（P135.3 起）：控制台一行验明「哪版构建 + 哪套引擎在跑」。
  console.info(
    `[festival] build=${document.querySelector<HTMLMetaElement>("meta[name=build]")?.content ?? "?"} sway=anime.js fireworks=three.js garland=${GARLAND.length}`,
  );

  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const root = rootRef.current;
    if (!root) return;
    const anims: ReturnType<typeof anime>[] = [];
    const sway = (
      img: HTMLImageElement | null,
      amp: number,
      dur: number,
      delay: number,
    ) => {
      if (!img) return;
      anims.push(
        anime({
          targets: img,
          rotate: [-amp, amp],
          easing: "easeInOutSine",
          duration: dur,
          delay,
          direction: "alternate",
          loop: true,
        }),
      );
    };
    const garlandImgs = root.querySelectorAll<HTMLImageElement>(".festival-decor-lantern img");
    GARLAND.forEach((cfg, i) => {
      sway(garlandImgs[i] ?? null, cfg.amp, cfg.dur, cfg.delay);
    });
    SIDE_LAMPS.forEach((cfg) => {
      sway(root.querySelector<HTMLImageElement>(cfg.sel), cfg.amp, cfg.dur, cfg.delay);
    });
    // 用户侧铁证：控制台看这行——lamps 该是 6（串 4 + 侧 2）。
    console.info(`[festival] sway=anime.js lamps=${anims.length}/6`);
    return () => {
      anims.forEach((a) => a.pause());
    };
  }, []);

  return (
    <>
      <FireworksCanvas sparse className="festival-fireworks-page" />
      <div aria-hidden className="festival-decor" ref={rootRef}>
        {/* 垂绳：抛物线 + 每盏一根金色吊线，绳端收金珠。 */}
        <div className="festival-decor-string">
          <svg className="festival-decor-rope" viewBox="0 0 480 40" preserveAspectRatio="none">
            <path d="M 6 6 Q 240 44 474 6" fill="none" stroke="#b8860b" strokeWidth="2.5" />
            <path d="M 6 6 Q 240 44 474 6" fill="none" stroke="#e6b45a" strokeWidth="1" />
            {HANGS.map((p, i) => (
              <line key={i} x1={p.x} y1={p.y} x2={p.x} y2={p.y + GARLAND[i].drop} stroke="#b8860b" strokeWidth="1.5" />
            ))}
            <circle cx="6" cy="6" r="3.5" fill="#e6b45a" />
            <circle cx="474" cy="6" r="3.5" fill="#e6b45a" />
          </svg>
          {GARLAND.map((lamp, i) => (
            <span
              key={i}
              className="festival-decor-lantern"
              style={{
                left: lamp.left,
                top: lamp.drop,
                width: lamp.width,
              }}
            >
              <img src={FESTIVAL_ASSETS.lanternSingle} alt="" loading="lazy" decoding="async" />
            </span>
          ))}
        </div>
        <div className="festival-lantern festival-lantern-left">
          <img src={FESTIVAL_ASSETS.lanternSingle} alt="" loading="lazy" decoding="async" />
        </div>
        <div className="festival-lantern festival-lantern-right">
          <img src={FESTIVAL_ASSETS.lanternSingle} alt="" loading="lazy" decoding="async" />
        </div>
      </div>
    </>
  );
}

export default NewYearDecor;