/**
 * 波 P138 社区专属赛事解锁 token 的本地存储。
 * 解锁后 30 天内同一浏览器免输入；过期或换赛事重输。
 * 只存 token——密码本身不落本地（后台编辑框里的才是原件）。
 */
const PREFIX = "apexnexus.unlock.";

export function unlockToken(tournamentId: string): string | null {
  if (typeof window === "undefined") return null;
  return window.localStorage.getItem(PREFIX + tournamentId);
}

export function saveUnlock(tournamentId: string, token: string): void {
  window.localStorage.setItem(PREFIX + tournamentId, token);
}

/** 读端点带 X-Unlock-Token——没 token 返回 undefined，请求头一个不加。 */
export function unlockHeaders(tournamentId: string): Record<string, string> | undefined {
  const token = unlockToken(tournamentId);
  return token ? { "X-Unlock-Token": token } : undefined;
}