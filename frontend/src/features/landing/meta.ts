import type { LandingMode, LandingOrder, LandingView } from "@/lib/types";

/** 三种落点方式（2026-12-16 维护者定的）。 */
export const LANDING_MODES: { value: LandingMode; label: string; hint: string }[] = [
  { value: "ship", label: "跳伞", hint: "比赛时各队自己跳" },
  { value: "random", label: "随机跳点", hint: "落点由游戏内随机，网站不抽签" },
  { value: "draft", label: "选点", hint: "开赛前各队轮流选" },
];

export function landingModeLabel(mode?: string | null): string {
  return LANDING_MODES.find((item) => item.value === mode)?.label ?? "跳伞";
}

export const LANDING_ORDERS: { value: LandingOrder; label: string; hint: string }[] = [
  { value: "straight", label: "顺序选点", hint: "首轮抽签一次，之后每轮沿用首轮顺序。" },
  { value: "snake", label: "蛇形选点", hint: "首轮抽签，第二轮倒序，之后正序和倒序交替。" },
  { value: "balanced", label: "三图均衡", hint: "仅限三张地图。首轮抽签，后两轮调整顺序，各队三轮顺位之和相差不超过 1。" },
  { value: "elo", label: "ELO 顺位", hint: "按上场名单的平均 ELO 从高到低排，同分抽签，之后每轮顺序不变。" },
];

export const FINISH_LEAD = 10;
export const TIMEOUT_RULE = "超时先跳过，队长可点「我回来了」排队补选。累计轮空 3 次后，下次轮到时由系统代选。";

export function orderInfo(order: LandingOrder) {
  return LANDING_ORDERS.find((item) => item.value === order) ?? { label: "选点顺位", hint: "以页面公布的顺位为准。" };
}

export type LandingChoice = { team: string; ends: string | null; map: string; spot: string };

/** 蛇形折返可能连续两次轮到同一队。选择只在当次倒计时和当前地图内有效。 */
export function pickRequest(view: LandingView, mapId: string, choice?: LandingChoice) {
  if (!choice || view.phase !== "picking" || !view.canPick || !view.current || !view.turnEnds) return;
  if (choice.team !== view.current || choice.ends !== view.turnEnds || choice.map !== mapId) return;
  const current = view.teams.find((t) => t.teamId === view.current);
  const map = view.maps.find((m) => m.id === mapId);
  if (!current || current.picks[mapId] || !map?.spots?.some((s) => s.id === choice.spot)) return;
  if (view.teams.some((t) => t.picks[mapId] === choice.spot)) return;
  const payload = { map: mapId, spot: choice.spot };
  // 普通队长保留原有提交宽限。能代选的账号需要服务器核对队伍和轮次。
  return view.canManage ? { ...payload, expectedTeam: view.current, turnEnds: view.turnEnds } : payload;
}

/** 剩余时间：不到一小时写 mm:ss，更长的写小时和分钟。 */
export function countdownText(ms: number): string {
  const total = Math.max(0, Math.ceil(ms / 1000));
  if (total >= 3600) {
    const hours = Math.floor(total / 3600);
    const minutes = Math.floor((total % 3600) / 60);
    return hours >= 24 ? `${Math.floor(hours / 24)} 天 ${hours % 24} 小时` : `${hours} 小时 ${minutes} 分`;
  }
  return `${String(Math.floor(total / 60)).padStart(2, "0")}:${String(total % 60).padStart(2, "0")}`;
}
