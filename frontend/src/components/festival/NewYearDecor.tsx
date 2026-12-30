import { FESTIVAL_ASSETS } from "@/lib/festival";

/**
 * 新年主题顶栏装饰层（波 P132）：顶部灯笼串通栏 + 两侧单灯。
 *
 * 只在 AppShell 里挂，且要「evo 皮肤 + 总闸开 + 不在杯赛页」三个条件同时成立——
 * 整层 fixed 在内容之上、header（z-40）之下；灯笼串从顶部垂下压在 header
 * 下沿，单灯分挂左右两侧，滚动时从毛玻璃后面穿过去。世界尽头杯页自带
 * 合作方天空配色，整层让位。
 */
export function NewYearDecor() {
  return (
    <div aria-hidden className="festival-decor">
      <div className="festival-decor-string">
        <img src={FESTIVAL_ASSETS.lanternString} alt="" loading="lazy" decoding="async" />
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