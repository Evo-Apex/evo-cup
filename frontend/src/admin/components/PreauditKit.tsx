import { useMemo, useState } from "react";
import { AlertTriangle, Copy, Eye, ScanLine, Sparkles } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * 波 P110 · 选手截图预审的前台展示件。
 *
 * 三样东西，都围绕同一个目标：审核员不用猜。
 *
 *   PreauditBadge  列表行内徽章 —— 什么档、多少分、为什么
 *   PreauditDetail 审核弹窗里的完整结论 —— 人话建议 + 规则 + 软信号
 *   AnnotatedShot  带框的截图 —— 赛季行 / 排位表头 / 勋章墙导航直接画在图上
 *
 * 为什么不塞进 PlayerVerificationPanel：那个文件 1373 行，已经是队列 +
 * 弹窗 + 缩略图 + 缩放层的集合。预审是插进来的一层，独立文件才能整块删掉
 * 而不伤到原队列。
 */

// ------------------------------------------------------------------ 类型

export type PreauditTier = "auto" | "fast" | "look" | "manual";

/** 一个高亮框。坐标归一化 0-1，跟原图多大无关。 */
export interface PreauditBox {
  kind: "season" | "rank-header" | "counter" | "nav" | "career" | "tp-app" | string;
  text: string;
  x0: number;
  y0: number;
  x1: number;
  y1: number;
}

export interface PreauditSlot {
  slot: string;
  url: string;
  width: number;
  height: number;
  kind: string;
  season: number;
  mode: string;
  family: string;
  isRanked: boolean;
  nLines: number;
  lines: string[];
  votes: Record<string, number>;
}

export interface PreauditResult {
  userId: string;
  tier: PreauditTier;
  tierLabel: string;
  confidence: number;
  rules: string[];
  softSignals: string[];
  suggestions: string[];
  dupKind: string;
  dupDistance: number;
  dupNcc: number;
  rankSlot?: PreauditSlot | null;
  histSlot?: PreauditSlot | null;
  boxesRank?: PreauditBox[] | null;
  boxesHist?: PreauditBox[] | null;
  engineVersion?: string;
  errorReason?: string;
  computedAt?: string;
}

/** 队列行上挂的预审摘要（字段少，不必带 boxes）。 */
export type PreauditSummary = Pick<
  PreauditResult,
  "tier" | "tierLabel" | "confidence" | "rules" | "softSignals" | "dupKind" | "suggestions"
> &
  Partial<Pick<PreauditResult, "userId" | "engineVersion">>;

// ------------------------------------------------------------------ 配色

/**
 * 档位配色沿用队列已有的四个语义色，不新造一套：
 *
 *   auto   绿   —— 20 人审过 0 错，敢直接过
 *   fast   青   —— 略缩图扫一眼
 *   look   橙   —— 12% 出错，得看
 *   manual 红   —— 57% 出错，必须细看
 *
 * 数字来自 77 人三轮反标的实测错误率，写在 TIER_META.rate 里 ——
 * 审核员看徽章时该知道「这一档历史准确率多少」。
 */
export const TIER_META: Record<
  PreauditTier,
  { label: string; cls: string; dot: string; rate: string }
> = {
  auto: {
    label: "可直接通过",
    cls: "border-emerald-500/50 bg-emerald-500/10 text-emerald-300",
    dot: "bg-emerald-400",
    rate: "实测错误率 0%",
  },
  fast: {
    label: "略缩图扫一眼",
    cls: "border-sky-500/50 bg-sky-500/10 text-sky-300",
    dot: "bg-sky-400",
    rate: "实测错误率 0%",
  },
  look: {
    label: "看图判断",
    cls: "border-amber-500/50 bg-amber-500/10 text-amber-300",
    dot: "bg-amber-400",
    rate: "实测错误率 12%",
  },
  manual: {
    label: "人工细看",
    cls: "border-red-500/50 bg-red-500/10 text-red-300",
    dot: "bg-red-400",
    rate: "实测错误率 57%",
  },
};

/** 框的配色。红 = 排位证据，蓝 = 页面类型证据，黄 = 生涯，紫 = 第三方。 */
const BOX_STYLE: Record<string, { stroke: string; label: string; zh: string }> = {
  season: { stroke: "#f0506e", label: "S", zh: "赛季行" },
  "rank-header": { stroke: "#3fb950", label: "R", zh: "排位表头" },
  counter: { stroke: "#d29922", label: "N", zh: "拥有数" },
  nav: { stroke: "#58a6ff", label: "V", zh: "勋章墙导航" },
  career: { stroke: "#e3b341", label: "C", zh: "生涯数据" },
  "tp-app": { stroke: "#bc8cff", label: "T", zh: "第三方 app" },
};

/** 框图例，给审核员看每个颜色是什么意思。 */
export function BoxLegend({ className }: { className?: string }) {
  return (
    <div className={cn("flex flex-wrap items-center gap-x-3 gap-y-1", className)}>
      {Object.entries(BOX_STYLE).map(([k, v]) => (
        <span key={k} className="inline-flex items-center gap-1.5 text-[11px] text-muted">
          <span
            className="inline-block h-2.5 w-2.5 shrink-0 border"
            style={{ borderColor: v.stroke, background: `${v.stroke}22` }}
          />
          {v.zh}
        </span>
      ))}
    </div>
  );
}

// ------------------------------------------------------------------ 徽章

/**
 * 列表行内徽章。
 *
 * 排序规则跟 review-lab 的看板一致：档位在最前，同图信号紧跟其后 ——
 * 「100% 可直接通过」和「两槽同图」并排出现过一次，那次是 bug（同图
 * 该压到 manual 且封顶 50 分），修完这两枚徽章互斥。留着 dup 徽章是因为
 * 重算中途可能还有旧数据没刷。
 */
export function PreauditBadge({ p, className }: { p?: PreauditSummary | null; className?: string }) {
  if (!p || !p.tier) {
    return (
      <span
        className={cn(
          "inline-flex items-center gap-1 border border-dashed border-line px-1.5 py-0.5 text-[10px] text-muted/60",
          className,
        )}
        title="还没跑过预审"
      >
        <ScanLine className="h-3 w-3" />
        未预审
      </span>
    );
  }
  const meta = TIER_META[p.tier] ?? TIER_META.manual;
  const dup = p.dupKind === "铁同图" || p.dupKind === "近同图";
  const ruleN = p.rules?.length ?? 0;
  return (
    <span className={cn("inline-flex flex-wrap items-center gap-1", className)}>
      <span
        className={cn("inline-flex items-center gap-1 border px-1.5 py-0.5 text-[10px] leading-none", meta.cls)}
        title={`${meta.label} · ${meta.rate}`}
      >
        <span className={cn("h-1.5 w-1.5 rounded-full", meta.dot)} />
        {p.confidence}%
        <span className="opacity-70">{p.tierLabel || meta.label}</span>
      </span>
      {dup && (
        <span
          className="inline-flex items-center gap-1 border border-red-500/50 bg-[#3d1116] px-1.5 py-0.5 text-[10px] leading-none text-red-300"
          title={`两槽同一张图 · NCC ${p.confidence !== undefined ? "" : ""}${p.dupKind}`}
        >
          <Copy className="h-3 w-3" />
          {p.dupKind}
        </span>
      )}
      {ruleN > 0 && (
        <span
          className="inline-flex items-center gap-1 border border-line bg-void/60 px-1.5 py-0.5 text-[10px] leading-none text-muted"
          title={p.rules.join(" · ")}
        >
          <AlertTriangle className="h-3 w-3" />
          规则 {ruleN}
        </span>
      )}
    </span>
  );
}

// ------------------------------------------------------------------ 详情块

/**
 * 审核弹窗里的完整预审结论。
 *
 * 建议是人话（后端 suggest() 出的），规则是机器口径。两块都给：
 * 审核员看建议就够，想较准时能看见机器凭什么这么判。
 */
export function PreauditDetail({ p }: { p?: PreauditSummary | null }) {
  if (!p || !p.tier) return null;
  const meta = TIER_META[p.tier] ?? TIER_META.manual;
  return (
    <div className="space-y-2.5 border border-line bg-void/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className={cn("inline-flex items-center gap-1.5 border px-2 py-1 text-xs", meta.cls)}>
          <span className={cn("h-2 w-2 rounded-full", meta.dot)} />
          <Num>{p.confidence}%</Num>
          {p.tierLabel || meta.label}
        </span>
        <span className="text-[11px] text-muted">{meta.rate}</span>
        {p.dupKind && (
          <span className="inline-flex items-center gap-1 border border-red-500/50 bg-[#3d1116] px-2 py-1 text-xs text-red-300">
            <Copy className="h-3 w-3" />
            {p.dupKind}
          </span>
        )}
      </div>

      {(p.suggestions?.length ?? 0) > 0 && (
        <ul className="space-y-1">
          {p.suggestions.map((s, i) => (
            <li key={i} className="flex gap-1.5 text-xs text-fg/85">
              <Sparkles className="mt-0.5 h-3 w-3 shrink-0 text-ember/70" />
              <span>{s}</span>
            </li>
          ))}
        </ul>
      )}

      {((p.rules?.length ?? 0) > 0 || (p.softSignals?.length ?? 0) > 0) && (
        <div className="space-y-1.5 border-t border-line/60 pt-2">
          {(p.rules?.length ?? 0) > 0 && (
            <div className="flex flex-wrap items-start gap-1.5">
              <span className="mt-0.5 shrink-0 text-[10px] uppercase tracking-wide text-red-400/80">规则</span>
              <div className="flex flex-wrap gap-1">
                {p.rules.map((r, i) => (
                  <span key={i} className="border border-red-500/40 px-1.5 py-0.5 text-[10px] text-red-300/90">
                    {r}
                  </span>
                ))}
              </div>
            </div>
          )}
          {(p.softSignals?.length ?? 0) > 0 && (
            <div className="flex flex-wrap items-start gap-1.5">
              <span className="mt-0.5 shrink-0 text-[10px] uppercase tracking-wide text-muted">软信号</span>
              <div className="flex flex-wrap gap-1">
                {p.softSignals.map((r, i) => (
                  <span key={i} className="border border-line px-1.5 py-0.5 text-[10px] text-muted">
                    {r}
                  </span>
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

// ------------------------------------------------------------------ 拉框

/**
 * 带框的截图。
 *
 * 框画在 <svg viewBox="0 0 1 1"> 上，坐标已经是 0-1，所以缩略图和全图
 * 共用同一份数据，不需要按显示尺寸换算。preserveAspectRatio="none" 是关键 ——
 * img 是 object-cover 铺满的，svg 必须跟着一起拉伸才对得上。
 *
 * 默认只显示 5 个「要害框」（赛季 / 排位表头 / 拥有数 / 导航 / 生涯），
 * 点开才全显示。第三方 app 那种 135 行的长图全铺开就是一片糊。
 */
export function AnnotatedShot({
  src,
  boxes,
  label,
  className,
  compact = true,
}: {
  src: string;
  boxes?: PreauditBox[] | null;
  label: string;
  className?: string;
  compact?: boolean;
}) {
  const [showAll, setShowAll] = useState(!compact);
  const [broken, setBroken] = useState(false);

  const shown = useMemo(() => {
    const all = boxes ?? [];
    if (showAll) return all;
    return all.filter((b) => ["season", "rank-header", "counter", "nav", "career"].includes(b.kind));
  }, [boxes, showAll]);

  if (!src || broken) {
    return (
      <div className={cn("flex h-24 items-center justify-center border border-dashed border-line text-[11px] text-muted/70", className)}>
        {label}未上传
      </div>
    );
  }

  return (
    <div className={cn("relative border border-line bg-void/60", className)}>
      <img
        src={src}
        alt={`${label}截图`}
        className="block w-full"
        onError={() => setBroken(true)}
      />
      {shown.length > 0 && (
        <svg
          viewBox="0 0 1 1"
          preserveAspectRatio="none"
          className="pointer-events-none absolute inset-0 h-full w-full"
          aria-hidden
        >
          {shown.map((b, i) => {
            const st = BOX_STYLE[b.kind] ?? BOX_STYLE.season;
            const w = Math.max(b.x1 - b.x0, 0.004);
            const h = Math.max(b.y1 - b.y0, 0.004);
            return (
              <g key={i}>
                <rect
                  x={b.x0}
                  y={b.y0}
                  width={w}
                  height={h}
                  fill={`${st.stroke}1f`}
                  stroke={st.stroke}
                  strokeWidth={0.0025}
                  vectorEffect="non-scaling-stroke"
                />
              </g>
            );
          })}
        </svg>
      )}
      {boxes && boxes.length > 0 && (
        <div className="absolute bottom-0 left-0 right-0 flex items-center justify-between gap-2 bg-void/80 px-1.5 py-0.5">
          <span className="text-[10px] text-muted">
            {shown.length}/{boxes.length} 个框
          </span>
          {compact && (
            <button
              type="button"
              onClick={() => setShowAll((v) => !v)}
              className="inline-flex items-center gap-1 text-[10px] text-ember/80 transition-colors hover:text-ember"
            >
              <Eye className="h-3 w-3" />
              {showAll ? "只看要害" : "全部"}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * 槽位视图：两张带框的图并排，下面各带一行槽结论。
 *
 * ScreenshotCompare 那个只管两张图并排，不带框也不带 OCR 结论；
 * 这个是预审版，多出来的正是审核员要的东西 ——「哪一张的赛季行读出来了」。
 */
export function AnnotatedCompare({
  rank,
  hist,
  boxesRank,
  boxesHist,
}: {
  rank?: string;
  hist?: string;
  boxesRank?: PreauditBox[] | null;
  boxesHist?: PreauditBox[] | null;
}) {
  const a: [string, string, PreauditBox[] | null | undefined][] = [
    ["排位数据页", rank ?? "", boxesRank],
    ["历史段位勋章墙", hist ?? "", boxesHist],
  ];
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {a.map(([label, url, boxes]) => (
        <div key={label} className="space-y-1">
          <div className="flex items-center justify-between">
            <span className="text-[11px] text-muted">{label}</span>
            <span className="text-[11px] text-muted/70">{boxes?.length ?? 0} 个框</span>
          </div>
          <AnnotatedShot src={url} boxes={boxes} label={label} />
        </div>
      ))}
    </div>
  );
}

function Num({ children }: { children: React.ReactNode }) {
  return <span className="tabular-nums font-semibold">{children}</span>;
}