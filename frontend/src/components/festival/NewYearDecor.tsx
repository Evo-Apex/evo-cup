import { FESTIVAL_ASSETS } from "@/lib/festival";

/**
 * 新年主题顶栏装饰层（波 P132 + P133 重构）：顶部灯笼串 + 两侧单灯。
 *
 * P133 起灯笼串不再用一整张 lantern-string 图（五盏一起晃太假、整图还压内容），
 * 改成 HTML 排布：SVG 垂绳（抛物线 + 每盏一根吊线）+ 五张 lantern-single，
 * 每盏独立摆动、负延迟错拍——中间「福」灯最大，往两侧递减。
 * 整串从 52rem 收到 30rem 并左移 42%，标题区让出来。
 *
 * 只在 AppShell 里挂，且要「evo 皮肤 + 总闸开 + 不在杯赛页」三个条件同时成立——
 * 整层 fixed 在内容之上、header（z-40）之下；滚动时从毛玻璃后面穿过去。
 */

/** 五盏灯沿垂绳的挂点：left% / 顶偏移 / 宽 / 摆动延迟（负延迟=错拍）。 */
const GARLAND = [
  { left: "4%", drop: 2, width: 52, delay: "0s" },
  { left: "27%", drop: 12, width: 60, delay: "-1.3s" },
  { left: "50%", drop: 17, width: 70, delay: "-2.6s" },
  { left: "73%", drop: 12, width: 60, delay: "-3.9s" },
  { left: "96%", drop: 2, width: 52, delay: "-5.2s" },
] as const;

export function NewYearDecor() {
  return (
    <div aria-hidden className="festival-decor">
      <div className="festival-decor-string">
        {/* 垂绳：抛物线 + 每盏一根金色吊线，绳端收金珠。 */}
        <svg className="festival-decor-rope" viewBox="0 0 480 40" preserveAspectRatio="none">
          <path d="M 6 6 Q 240 44 474 6" fill="none" stroke="#b8860b" strokeWidth="2.5" />
          <path d="M 6 6 Q 240 44 474 6" fill="none" stroke="#e6b45a" strokeWidth="1" />
          {[
            { x: 19, y: 12 },
            { x: 130, y: 24 },
            { x: 240, y: 29 },
            { x: 350, y: 24 },
            { x: 461, y: 12 },
          ].map((p, i) => (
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
  );
}

export default NewYearDecor;