import { FireworksCanvas } from "@/components/festival/FireworksCanvas";
import { FESTIVAL_ASSETS } from "@/lib/festival";

/**
 * 新年主题顶栏装饰层（波 P132 + P133/P135 重构）：全页烟花 + 灯笼串 + 两侧单灯。
 *
 * P135 三改：
 *  1. 全页烟花层——FireworksCanvas 的 sparse 变体挂在这里，fixed 全屏、screen
 *     混合、低密度；首屏 hero 里还有一层常规密度，两层错开不抢。
 *  2. 灯笼串五盏改四盏（用户点名删中间那盏），SVG 垂绳 + 吊线跟着收。
 *  3. 每盏独立摆动、负延迟错拍；幅度从 ±2° 提到 ±5°——60px 的灯上 2° 只有
 *     1-2px 位移，肉眼等于没动。
 *
 * 只在 AppShell 里挂，且要「evo 皮肤 + 总闸开 + 不在杯赛页」三个条件同时成立。
 */

/** 四盏灯沿垂绳的挂点：left% / 顶偏移 / 宽 / 摆动延迟（负延迟=错拍）。 */
const GARLAND = [
  { left: "6%", drop: 2, width: 54, delay: "0s" },
  { left: "34%", drop: 13, width: 66, delay: "-1.4s" },
  { left: "66%", drop: 13, width: 66, delay: "-2.8s" },
  { left: "94%", drop: 2, width: 54, delay: "-4.2s" },
] as const;

/** 吊线锚点（绳上坐标，viewBox 480 宽）。 */
const HANGS = [
  { x: 29, y: 12 },
  { x: 163, y: 27 },
  { x: 317, y: 27 },
  { x: 451, y: 12 },
];

export function NewYearDecor() {
  // 诊断金丝雀（P135.3）：控制台直接读「html 戳 + 跑着的 GARLAND 盏数」，
  // 缓存/部署竞态排查不用再翻 nginx log（/static/ 是 access_log off）。
  console.info(
    `[festival] build=${document.querySelector<HTMLMetaElement>("meta[name=build]")?.content ?? "?"} garland=${GARLAND.length}`,
  );
  return (
    <>
      <FireworksCanvas sparse className="festival-fireworks-page" />
      <div aria-hidden className="festival-decor">
        <div className="festival-decor-string">
          {/* 垂绳：抛物线 + 每盏一根金色吊线，绳端收金珠。 */}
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
                ["--festival-lamp-delay" as string]: lamp.delay,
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