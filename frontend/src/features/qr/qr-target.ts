/**
 * 波 P116：二维码目标链接的纯函数层（无 DOM 依赖，单测直吃）。
 *
 * 设计见 docs/plans/后台二维码生成页_v0.1.md：
 *  - QR_PRESETS 是「页面选择器」的事实源——站内公开页全量地图（爸爸点名要反馈页/组队页这类，
 *    不是只有赛事）；赛事详情是动态项，带 slug。
 *  - buildQrTarget 把「预设 + slug + 自定义 URL + utm 开关」拼成最终 URL：
 *    · 自定义 URL 只放行 http(s):// 绝对地址与 / 开头站内相对路径——
 *      `javascript:` 之类的码扫出来是攻击面，挡在纯函数里而不是靠 UI 自觉；
 *    · utm 开关挂 utm_source=qr / utm_medium=scan / utm_campaign=<label>，
 *      站点分析（AnalyticsTracker）现成吃查询串，扫码归因零后端。
 */

export interface QrPreset {
  key: string;
  /** 下拉分组名（optgroup）。 */
  group: string;
  label: string;
  /** 站内路径；"tournament" 为动态项（拼 slug）。 */
  path: string;
  /** 选项尾部的小字提示（登录墙之类）。 */
  note?: string;
}

export const QR_PRESETS: QrPreset[] = [
  { key: "home", group: "站点", label: "站点首页", path: "/" },
  { key: "tournaments", group: "站点", label: "赛事大厅", path: "/tournaments" },
  { key: "points", group: "站点", label: "积分中心", path: "/points" },
  { key: "tools", group: "站点", label: "工具", path: "/tools" },
  { key: "tournament", group: "赛事与战队", label: "赛事详情（报名页）", path: "/tournaments" },
  { key: "teams", group: "赛事与战队", label: "战队名录 · 组队", path: "/teams" },
  { key: "transfers", group: "赛事与战队", label: "招募大厅 · 自由选手市场", path: "/transfers" },
  { key: "hall", group: "赛事与战队", label: "大厅（找队 / 找赛事）", path: "/hall" },
  { key: "my-tournaments", group: "选手", label: "我的赛事", path: "/my-tournaments", note: "未登录会落登录页" },
  { key: "profile", group: "选手", label: "个人中心", path: "/profile", note: "未登录会落登录页" },
  { key: "news", group: "社区", label: "资讯", path: "/news" },
  { key: "feedback", group: "社区", label: "反馈", path: "/feedback" },
  { key: "casual-votes", group: "社区", label: "娱乐赛投票", path: "/casual-votes" },
];

export interface QrTargetInput {
  /** QR_PRESETS 的 key，或 "custom"。 */
  preset: string;
  /** preset=tournament 时的赛事 slug。 */
  slug?: string;
  /** preset=custom 时的 URL：http(s) 绝对，或 / 开头站内路径。 */
  custom?: string;
  /** 站点基地址（默认调用方传 window.location.origin）；末尾斜杠容错。 */
  base?: string;
  /** utm 开关（波 P116 一期就带，站点分析白赚归因）。 */
  utm?: boolean;
  /** utm_campaign 的取值；缺省按 slug → 预设 key 推。 */
  campaign?: string;
}

export interface QrTargetResult {
  url: string | null;
  error?: string;
}

function joinBase(base: string, path: string): string {
  return base.replace(/\/+$/, "") + path;
}

export function buildQrTarget(input: QrTargetInput): QrTargetResult {
  const base = (input.base ?? "").trim();
  const preset = QR_PRESETS.find((p) => p.key === input.preset);
  let url: string;

  if (input.preset === "custom") {
    const raw = (input.custom ?? "").trim();
    if (!raw) return { url: null, error: "填一个 URL，或换回预设页面" };
    if (/^https?:\/\//i.test(raw)) {
      url = raw;
    } else if (raw.startsWith("/")) {
      if (!base) return { url: null, error: "站内相对路径需要站点基地址" };
      url = joinBase(base, raw);
    } else {
      // 白名单在这里合拢：既不是 http(s) 绝对地址也不是 / 开头——
      // javascript:、data:、裸主机名一律不进码。
      return { url: null, error: "URL 要以 http(s):// 开头，或以 / 开头走站内路径" };
    }
  } else if (preset) {
    if (preset.key === "tournament") {
      const slug = (input.slug ?? "").trim();
      if (!slug) return { url: null, error: "先选一场赛事" };
      url = joinBase(base, `/tournaments/${encodeURIComponent(slug)}`);
    } else {
      url = joinBase(base, preset.path);
    }
  } else {
    return { url: null, error: `未知预设：${input.preset}` };
  }

  if (!input.utm) return { url };

  try {
    const u = new URL(url);
    if (!u.searchParams.has("utm_source")) u.searchParams.set("utm_source", "qr");
    if (!u.searchParams.has("utm_medium")) u.searchParams.set("utm_medium", "scan");
    if (!u.searchParams.has("utm_campaign")) {
      u.searchParams.set("utm_campaign", (input.campaign ?? "").trim() || input.slug?.trim() || preset?.key || "site");
    }
    return { url: u.toString() };
  } catch {
    // URL 解析不了说明 base 也是脏的——原样透出，预览区看得见。
    return { url };
  }
}

/** logo 占 QR 面积比的告警阈值（0.22 = 22% 面积）。 */
export const LOGO_AREA_LIMIT = 0.22;

/** logo 边长百分比（占 QR 边长）→ 面积比。 */
export function logoAreaRatio(sidePercent: number): number {
  const side = sidePercent / 100;
  return side * side;
}