import { FESTIVAL_ASSETS } from "@/lib/festival";

/**
 * 新年主题顶栏装饰层（波 P131 丁未羊年）：两侧悬挂的灯笼。
 *
 * 只在 AppShell 里挂，且要「evo 皮肤 + 总闸开 + 不在杯赛页」三个条件同时成立——
 * 灯笼是 fixed 在内容之上的纯装饰（pointer-events: none，定位与摆动全在
 * festival.css 的 .festival-lantern*），天头线则贴在 header 内部（AppShell 自己渲染）。
 * 世界尽头杯页自带合作方天空配色，整层让位。
 */
export function NewYearDecor() {
  return (
    <div aria-hidden className="festival-decor">
      <div className="festival-lantern festival-lantern-left">
        <img src={FESTIVAL_ASSETS.lanternPair} alt="" loading="lazy" decoding="async" />
      </div>
      <div className="festival-lantern festival-lantern-right">
        <img src={FESTIVAL_ASSETS.lanternPair} alt="" loading="lazy" decoding="async" />
      </div>
    </div>
  );
}

export default NewYearDecor;