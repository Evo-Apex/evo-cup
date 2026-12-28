import { useCallback, useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Copy,
  KeyRound,
  Play,
  RefreshCw,
  RotateCcw,
  Save,
  Terminal,
} from "lucide-react";

import { ApiError, api } from "@/lib/api";
import { thumbUrl } from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  EmptyBlock,
  ErrorBlock,
  Metric,
  PageHeader,
  Panel,
  PanelHead,
  SkeletonTiles,
  TableWrap,
  THead,
  TH,
  TR,
  TD,
  Toolbar,
  ToolbarField,
} from "@/admin/components/AdminKit";

/** 后端 error 回包转一句话。ApiError 是 lib/api 的类，没导出 helper。 */
function apiError(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  if (e instanceof Error) return e.message;
  return "请求失败";
}
import {
  AnnotatedCompare,
  BoxLegend,
  PreauditDetail,
  TIER_META,
  type PreauditResult,
  type PreauditSummary,
} from "@/admin/components/PreauditKit";
import { VERIFY_FILTERS } from "@/admin/components/verifyStatus";
import { Pager } from "@/admin/components/Pager";

/**
 * /admin/preaudit —— 选手截图预审的设置页与队列页。
 *
 * 四块：
 *   顶部  统计 —— 各档多少人、多少同图、引擎版本
 *   队列  每行一个选手，预审结论 + 带框截图 + 人审按钮
 *   阈值  分流档位 / 同图判定 / 赛季 / 扣分 / 词表，全部落 KV
 *   密钥  拉训练数据的 token，建 / 吊销 / curl 示例
 *
 * 队列和阈值放同一页而不是拆两页：调阈值的时候要在右边看见「这批人怎么动的」。
 * 拆成两页来回切，调参就变成盲调。
 */

const TIER_FILTERS = [
  { value: "all", label: "全部档位" },
  { value: "auto", label: "可直接通过" },
  { value: "fast", label: "略缩图扫一眼" },
  { value: "look", label: "看图判断" },
  { value: "manual", label: "人工细看" },
];

interface QueueRow {
  userId: string;
  username: string;
  nickname?: string;
  eaId?: string;
  qq?: string;
  avatarUrl?: string;
  rankScreenshotUrl: string;
  historyRankScreenshotUrl: string;
  verifyStatus: string;
  tier: string;
  tierLabel: string;
  confidence: number;
  rules: string[];
  softSignals: string[];
  suggestions: string[];
  dupKind: string;
  dupDistance: number;
  dupNcc: number;
  rankSlot?: PreauditResult["rankSlot"];
  histSlot?: PreauditResult["histSlot"];
  boxesRank?: PreauditResult["boxesRank"];
  boxesHist?: PreauditResult["boxesHist"];
  engineVersion: string;
  errorReason?: string;
  computedAt?: string;
  verdict?: { decision: string; note: string; ocrVerdict?: string; source?: string } | null;
}

export default function PreauditPage() {
  const qc = useQueryClient();
  const [status, setStatus] = useState("pending");
  const [tier, setTier] = useState("all");
  const [q, setQ] = useState("");
  const [tab, setTab] = useState<"queue" | "train" | "settings" | "keys">("queue");
  const [open, setOpen] = useState<QueueRow | null>(null);
  const [running, setRunning] = useState(false);
  const [jobId, setJobId] = useState<string | null>(null);
  const [toast, setToast] = useState<string>("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  const flash = useCallback((m: string) => {
    setToast(m);
    window.setTimeout(() => setToast(""), 4000);
  }, []);

  const qs = useMemo(() => {
    const p = new URLSearchParams();
    if (status) p.set("status", status);
    if (tier && tier !== "all") p.set("tier", tier);
    if (q.trim()) p.set("q", q.trim());
    p.set("limit", String(pageSize));
    // offset 而不是 page：后端 Queue 收的是 offset（P117 就是收了 limit 没给
    // 前端翻页的入口，652 人硬塞进 limit=50 的一屏，「没有分页」其实是
    // 「没有第二页」——数据只取了 50 条，total 倒是老实返回了 652）。
    if (page > 1) p.set("offset", String((page - 1) * pageSize));
    return p.toString();
  }, [status, tier, q, page, pageSize]);

  // 换筛选就回第一页。不然在第 7 页改成 tier=manual、结果只剩 2 页，
  // 请求带着 offset=150 打过去，队列一片空白而 total 明明不是 0。
  useEffect(() => {
    setPage(1);
  }, [status, tier, q]);

  const queue = useQuery({
    queryKey: ["preaudit", "queue", qs],
    queryFn: () => api.get<{ items: QueueRow[]; total: number }>(`/admin/preaudit?${qs}`),
  });
  const stats = useQuery({
    queryKey: ["preaudit", "stats"],
    queryFn: () => api.get<Stats>("/admin/preaudit/stats"),
  });
  const settings = useQuery({
    queryKey: ["preaudit", "settings"],
    queryFn: () => api.get<SettingsResp>("/admin/preaudit/settings"),
  });
  const keys = useQuery({
    queryKey: ["preaudit", "keys"],
    queryFn: () => api.get<{ items: KeyRow[] }>("/admin/preaudit/keys"),
  });
  const detail = useQuery({
    queryKey: ["preaudit", "detail", open?.userId],
    queryFn: () => api.get<DetailResp>(`/admin/preaudit/${open!.userId}`),
    enabled: Boolean(open),
  });

  // 全量重算走后台、前端轮进度。652 人走 sidecar 要几分钟，同步跑必然撞网关的
  // 响应超时——生产上实锤过一次：点「全部重算」拿到 504，回后台一看 total 429、
  // byTier 全是 look。跑批其实还在后台跑，只是响应丢了，页面上完全读不出来。
  const job = useQuery({
    queryKey: ["preaudit", "job", jobId],
    queryFn: () => api.get<JobState>(`/admin/preaudit/run/${jobId}`),
    enabled: Boolean(jobId),
    refetchInterval: (q) => ((q.state.data as JobState | undefined)?.finished ? false : 2000),
  });

  const runMut = useMutation({
    mutationFn: (vars: { force: boolean }) =>
      api.post<RunResp>("/admin/preaudit/run", { force: vars.force }),
    onSuccess: (r) => {
      if (r.async && r.job) {
        setJobId(r.job.id);
        return;
      }
      setRunning(false);
      flash(`跑完 ${r.done}/${r.scanned}，用时 ${Math.round((r.duration ?? 0) / 1e6)}s`);
      void qc.invalidateQueries({ queryKey: ["preaudit"] });
    },
    onError: (e) => {
      setRunning(false);
      flash(apiError(e));
    },
  });

  // 跑完收尾：停轮询、清 jobId、刷新队列与统计。
  const jobDone = Boolean(job.data?.finished);
  useEffect(() => {
    if (!jobDone) return;
    const j = job.data!;
    setRunning(false);
    setJobId(null);
    flash(
      j.err
        ? `跑批出错：${j.err}`
        : `跑完 ${j.done}/${j.scanned}${j.failed ? `，失败 ${j.failed}` : ""}，用时 ${j.elapsed}`,
    );
    void qc.invalidateQueries({ queryKey: ["preaudit"] });
  }, [jobDone, job.data, qc]);

  const saveMut = useMutation({
    mutationFn: (body: Record<string, string>) =>
      api.put<{ saved: number }>("/admin/preaudit/settings", body),
    onSuccess: (r) => {
      flash(`存了 ${r.saved} 项`);
      void qc.invalidateQueries({ queryKey: ["preaudit"] });
    },
    onError: (e) => flash(apiError(e)),
  });

  useEffect(() => {
    if (runMut.isPending) setRunning(true);
  }, [runMut.isPending]);

  return (
    <div className="space-y-4">
      <PageHeader
        eyebrow="PREAUDIT"
        title="预审"
        description={`引擎 ${stats.data?.engineVersion ?? "?"} · 已预审 ${stats.data?.total ?? 0} 人 · ${
          stats.data?.computedAt ? new Date(stats.data.computedAt).toLocaleString("zh-CN") : "还没跑过"
        }`}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={running}
              onClick={() => runMut.mutate({ force: false })}
              className="inline-flex items-center gap-1.5 border border-ember/60 bg-ember/10 px-3 py-1.5 text-xs text-ember transition-colors hover:bg-ember/20 disabled:opacity-50"
            >
              <Play className="h-3.5 w-3.5" />
              {running ? "跑批中…" : "跑未预审"}
            </button>
            <button
              type="button"
              disabled={running}
              onClick={() => runMut.mutate({ force: true })}
              className="inline-flex items-center gap-1.5 border border-line px-3 py-1.5 text-xs text-muted transition-colors hover:border-ember/50 hover:text-fg disabled:opacity-50"
            >
              <RefreshCw className={cn("h-3.5 w-3.5", running && "animate-spin")} />
              {running && job.data
                ? `${job.data.done}/${job.data.scanned}`
                : running
                  ? "排队中…"
                  : "全部重算"}
            </button>
          </div>
        }
      />

      {toast && (
        <div className="border border-ember/40 bg-ember/10 px-3 py-2 text-xs text-ember">{toast}</div>
      )}

      {/* ---- 统计 ---- */}
      {stats.isPending ? (
        <SkeletonTiles count={4} />
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Metric label="已预审" value={String(stats.data?.total ?? 0)} hint="有截图的人" />
          <Metric
            label="可直接通过"
            value={String(stats.data?.byTier?.auto ?? 0)}
            hint={rateHint(stats.data?.autoBad, stats.data?.autoTotal, "错误率")}
          />
          <Metric
            label="人工细看"
            value={String(stats.data?.byTier?.manual ?? 0)}
            hint={rateHint(stats.data?.manualBad, stats.data?.manualTotal, "驳回率")}
          />
          <Metric label="两槽同图" value={String(stats.data?.dup ?? 0)} hint="只交了一份证据" />
        </div>
      )}

      {/* ---- tab ---- */}
      <div className="flex items-center gap-1 border-b border-line">
        {(
          [
            ["queue", `队列 ${queue.data?.total ?? ""}`],
            ["train", "训练"],
            ["settings", "阈值与词表"],
            ["keys", `密钥 ${keys.data?.items?.length ?? 0}`],
          ] as const
        ).map(([k, label]) => (
          <button
            key={k}
            type="button"
            onClick={() => setTab(k)}
            className={cn(
              "-mb-px border-b-2 px-3 py-2 text-xs transition-colors",
              tab === k ? "border-ember text-fg" : "border-transparent text-muted hover:text-fg",
            )}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === "queue" && (
        <Panel>
          <PanelHead
            title="预审队列"
            hint="按待审核优先、置信度低优先排"
            actions={
              <Toolbar>
              <ToolbarField label="审核状态">
                <select
                  value={status}
                  onChange={(e) => setStatus(e.target.value)}
                  className="border border-line bg-void px-2 py-1 text-xs"
                >
                  {VERIFY_FILTERS.map((f) => (
                    <option key={f.value} value={f.value}>
                      {f.label}
                    </option>
                  ))}
                </select>
              </ToolbarField>
              <ToolbarField label="预审档位">
                <select
                  value={tier}
                  onChange={(e) => setTier(e.target.value)}
                  className="border border-line bg-void px-2 py-1 text-xs"
                >
                  {TIER_FILTERS.map((f) => (
                    <option key={f.value} value={f.value}>
                      {f.label}
                    </option>
                  ))}
                </select>
              </ToolbarField>
              <ToolbarField label="搜索">
                <input
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                  placeholder="用户名 / EA ID / QQ"
                  className="border border-line bg-void px-2 py-1 text-xs"
                />
              </ToolbarField>
            </Toolbar>
            }
          />

          {queue.isError ? (
            <ErrorBlock
              title="队列没加载出来"
              message={apiError(queue.error)}
              onRetry={() => void queue.refetch()}
            />
          ) : queue.isPending ? (
            <div className="p-6 text-xs text-muted">载入中…</div>
          ) : (queue.data?.items?.length ?? 0) === 0 ? (
            <EmptyBlock title="队列是空的" hint="换个筛选，或者点「跑未预审」" />
          ) : (
            <TableWrap>
              <THead>
                <TH>选手</TH>
                <TH>截图</TH>
                <TH>预审结论</TH>
                <TH>机器评判 / 人判</TH>
                <TH className="text-right">操作</TH>
              </THead>
              <tbody>
                {queue.data!.items.map((r) => (
                  <QueueTr key={r.userId} row={r} onOpen={() => setOpen(r)} flash={flash} />
                ))}
              </tbody>
            </TableWrap>
          )}
          <Pager
            total={queue.data?.total ?? 0}
            page={page}
            pageSize={pageSize}
            onPage={setPage}
            onPageSize={setPageSize}
            sizes={[25, 50, 100, 200]}
          />
        </Panel>
      )}

      {tab === "train" && <TrainPanel stats={stats.data} flash={flash} />}

      {tab === "settings" && (
        <SettingsTab
          resp={settings.data}
          saving={saveMut.isPending}
          onSave={(body) => saveMut.mutate(body)}
          flash={flash}
        />
      )}

      {tab === "keys" && (
        <KeysTab
          rows={keys.data?.items ?? []}
          loading={keys.isPending}
          onChanged={() => void qc.invalidateQueries({ queryKey: ["preaudit", "keys"] })}
          flash={flash}
        />
      )}

      {open && <DetailDialog row={open} detail={detail.data} onClose={() => setOpen(null)} flash={flash} />}
    </div>
  );
}

// ------------------------------------------------------------------ 队列行

function QueueTr({
  row,
  onOpen,
  flash,
}: {
  row: QueueRow;
  onOpen: () => void;
  flash: (m: string) => void;
}) {
  const qc = useQueryClient();
  const [ocr, setOcr] = useState(row.verdict?.ocrVerdict ?? "");
  const [dec, setDec] = useState(row.verdict?.decision ?? "");
  const vote = useMutation({
    mutationFn: (vars: { ocr: string; dec: string }) =>
      api.post(`/admin/preaudit/${row.userId}/verdict`, {
        preauditDecision: vars.dec,
        preauditOcr: vars.ocr,
        source: "queue",
      }),
    onSuccess: (_v, vars) => {
      setOcr(vars.ocr);
      setDec(vars.dec);
      const o = vars.ocr === "ok" ? "同意" : vars.ocr === "wrong" ? "错误" : "—";
      const d = vars.dec === "approved" ? "通过" : vars.dec === "rejected" ? "驳回" : "—";
      flash(`${row.username}：机器 ${o} · 人判 ${d}`);
      void qc.invalidateQueries({ queryKey: ["preaudit"] });
    },
    onError: (e) => flash(apiError(e)),
  });
  const recompute = useMutation({
    mutationFn: () => api.post(`/admin/preaudit/${row.userId}/recompute`, {}),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["preaudit"] });
    },
    onError: (e) => flash(apiError(e)),
  });

  const meta = TIER_META[(row.tier as keyof typeof TIER_META) ?? "manual"] ?? TIER_META.manual;

  return (
    <TR>
      <TD>
        <div className="flex items-center gap-2">
          <div className="min-w-0">
            <div className="truncate text-xs font-medium text-fg">{row.username}</div>
            <div className="truncate text-[10px] text-muted">
              {row.eaId || row.qq || row.userId.slice(0, 8)}
            </div>
          </div>
        </div>
      </TD>
      <TD>
        <div className="flex items-center gap-1.5">
          <Thumb src={shotURL(row, "rank")} label="排位数据页" lg />
          <Thumb src={shotURL(row, "hist")} label="勋章墙" lg />
        </div>
      </TD>
      <TD className="max-w-[340px]">
        <PreauditBadgeInline tier={meta} row={row} />
      </TD>
      <TD>
        <div className="flex flex-wrap items-center gap-1 text-[10px]">
          {dec === "approved" && (
            <span className="border border-emerald-500/40 px-1 py-0.5 text-emerald-300">通过</span>
          )}
          {dec === "rejected" && (
            <span className="border border-red-500/40 px-1 py-0.5 text-red-300">驳回</span>
          )}
          {dec === "need_review" && (
            <span className="border border-amber-500/40 px-1 py-0.5 text-amber-300">复审</span>
          )}
          {ocr === "ok" && <span className="border border-line px-1 py-0.5 text-muted">机器 ✓</span>}
          {ocr === "wrong" && (
            <span className="border border-red-500/40 px-1 py-0.5 text-red-300">机器 ✗</span>
          )}
          {!dec && !ocr && <span className="text-muted/50">未审</span>}
        </div>
        <div className="mt-1 flex flex-col gap-1">
          <div className="flex gap-1">
            <MiniBtn
              onClick={() => vote.mutate({ ocr: ocr === "ok" ? "" : "ok", dec })}
              label="同意"
              tone={ocr === "ok" ? "ok" : "plain"}
            />
            <MiniBtn
              onClick={() => vote.mutate({ ocr: ocr === "wrong" ? "" : "wrong", dec })}
              label="错误"
              tone={ocr === "wrong" ? "bad" : "plain"}
            />
          </div>
          <div className="flex gap-1">
            <MiniBtn
              onClick={() => vote.mutate({ ocr, dec: dec === "approved" ? "" : "approved" })}
              label="通过"
              tone={dec === "approved" ? "ok" : "plain"}
            />
            <MiniBtn
              onClick={() => vote.mutate({ ocr, dec: dec === "rejected" ? "" : "rejected" })}
              label="驳回"
              tone={dec === "rejected" ? "bad" : "plain"}
            />
          </div>
        </div>
      </TD>
      <TD className="text-right">
        <div className="flex justify-end gap-1">
          <MiniBtn onClick={onOpen} label="详情" tone="plain" />
          <MiniBtn onClick={() => recompute.mutate()} label="重算" tone="plain" />
        </div>
      </TD>
    </TR>
  );
}

function PreauditBadgeInline({ tier, row }: { tier: (typeof TIER_META)["manual"]; row: QueueRow }) {
  const dup = dupLabel(row);
  const reasons = reasonLines(row);
  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-center gap-1">
        <span
          className={cn("inline-flex items-center gap-1 border px-1.5 py-0.5 text-[11px] leading-none", tier.cls)}
          title={`置信度 ${row.confidence} · 仅同档内排序用`}
        >
          <span className={cn("h-1.5 w-1.5 rounded-full", tier.dot)} />
          {row.tierLabel || tier.label}
        </span>
        {dup && (
          <span
            className="inline-flex items-center gap-1 border border-red-500/50 bg-[#3d1116] px-1.5 py-0.5 text-[11px] leading-none text-red-300"
            title={`NCC ${row.dupNcc.toFixed(2)} · pHash 距离 ${row.dupDistance}`}
          >
            <Copy className="h-3 w-3" />
            {dup}
          </span>
        )}
        {(row.errorReason ?? "") !== "" && (
          <span
            className="inline-flex items-center gap-1 border border-amber-500/50 px-1.5 py-0.5 text-[11px] leading-none text-amber-300"
            title={row.errorReason}
          >
            <AlertTriangle className="h-3 w-3" />
            OCR 无响应
          </span>
        )}
      </div>
      {reasons.length > 0 && (
        <ul className="space-y-0.5">
          {reasons.map((r) => (
            <li key={r} className="flex gap-1 text-[11px] leading-snug text-muted">
              <span className="shrink-0 text-muted/50">·</span>
              <span className="min-w-0">{r}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** 结果+原因，review board 的词汇。原因是硬规则和建议去重后摊开——
 *  「历史段位槽是生涯页，缺勋章墙」「两个槽是同一张图，只交了一份证据」
 *  这些句子本来就在库里，队列列以前把它们缩成一个「规则 2」计数。 */
function reasonLines(row: QueueRow): string[] {
  const out: string[] = [];
  for (const r of [...(row.rules ?? []), ...(row.suggestions ?? [])]) {
    if (!out.includes(r)) out.push(r);
    if (out.length >= 3) break;
  }
  return out;
}

/** 拼接图 chip 的文案：铁同图 / 近同图带数值。 */
function dupLabel(row: QueueRow): string {
  if (row.dupKind === "铁同图") return `拼接图 · 铁同图 NCC ${row.dupNcc.toFixed(2)}`;
  if (row.dupKind === "近同图") return `拼接图 · 近同图 距离 ${row.dupDistance}`;
  return "";
}

/** 截图 URL 取值顺序：预审结果里的 slot.url → users 表的当前值。
 *
 *  slot.url 是「算这条结论时那张图」，row.rankScreenshotUrl 是「现在填的那张」。
 *  两者在选手换过图之后会不一致，而框和 OCR 结论都是对着 slot.url 那张算的——
 *  以 slot 为准才对得上。生产上前者才是有值的那个：QueueItem.RankURL 少了
 *  gorm column tag，三个字段全扫成零值（详见 runner.go 那段注释）。 */
function shotURL(row: QueueRow, which: "rank" | "hist"): string {
  const slot = which === "rank" ? row.rankSlot : row.histSlot;
  if (slot?.url) return slot.url;
  return which === "rank" ? row.rankScreenshotUrl : row.historyRankScreenshotUrl;
}

/** 截图缩略图。thumbUrl 把 .webp 换成 -thumb.webp，那是头像上传管线的产物；
 *  rank-proof / history-rank 的上传端点是波 P110 新写的，**没有生成缩略图**，
 *  所以 -thumb.webp 直接 404。这里加一道 onError 退回原图：缩略图能用就用，
 *  不能用就退，别再让审核员看一列空格。 */
function Thumb({ src, label, lg }: { src: string; label: string; lg?: boolean }) {
  const [full, setFull] = useState(false);
  const box = lg ? "h-16 w-24" : "h-8 w-11";
  if (!src) {
    return (
      <span className={cn("flex items-center justify-center border border-dashed border-line text-[10px] text-muted/60", box)}>
        缺
      </span>
    );
  }
  return (
    <span className={cn("block overflow-hidden border border-line bg-void/60", box)} title={label}>
      <img
        src={full ? src : thumbUrl(src)}
        alt={label}
        loading="lazy"
        className="h-full w-full object-cover"
        onError={() => setFull(true)}
      />
    </span>
  );
}

function MiniBtn({
  onClick,
  label,
  tone,
}: {
  onClick: () => void;
  label: string;
  tone: "ok" | "warn" | "bad" | "plain";
}) {
  const cls = {
    ok: "border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/15",
    warn: "border-amber-500/40 text-amber-300 hover:bg-amber-500/15",
    bad: "border-red-500/40 text-red-300 hover:bg-red-500/15",
    plain: "border-line text-muted hover:border-ember/50 hover:text-fg",
  }[tone];
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn("border px-2 py-1 text-[11px] leading-none transition-colors", cls)}
    >
      {label}
    </button>
  );
}

// ------------------------------------------------------------------ 详情弹窗

function DetailDialog({
  row,
  detail,
  onClose,
  flash,
}: {
  row: QueueRow;
  detail: DetailResp | undefined;
  onClose: () => void;
  flash: (m: string) => void;
}) {
  const qc = useQueryClient();
  const [note, setNote] = useState("");
  const [ocr, setOcr] = useState(row.verdict?.ocrVerdict ?? "");
  useEffect(() => {
    const h = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", h, true);
    return () => window.removeEventListener("keydown", h, true);
  }, [onClose]);

  const vote = useMutation({
    mutationFn: (vars: { decision: string; ocr: string }) =>
      api.post(`/admin/preaudit/${row.userId}/verdict`, {
        preauditDecision: vars.decision,
        preauditOcr: vars.ocr,
        preauditNote: note,
        source: "queue",
      }),
    onSuccess: () => {
      flash("判决已记");
      void qc.invalidateQueries({ queryKey: ["preaudit"] });
      onClose();
    },
    onError: (e) => flash(apiError(e)),
  });

  const res = detail?.result;

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-void/80 p-4">
      <div className="w-full max-w-4xl border border-line bg-panel">
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <div>
            <div className="text-sm font-medium">{row.username}</div>
            <div className="text-[11px] text-muted">
              {res?.engineVersion ?? row.engineVersion} · {row.confidence}% · {row.tierLabel}
            </div>
          </div>
          <button type="button" onClick={onClose} className="text-xs text-muted hover:text-fg">
            关闭
          </button>
        </div>

        <div className="space-y-4 p-4">
          <PreauditDetail p={res ?? undefined} />

          <div className="space-y-2">
            <BoxLegend />
            <AnnotatedCompare
              rank={shotURL(row, "rank")}
              hist={shotURL(row, "hist")}
              boxesRank={res?.boxesRank}
              boxesHist={res?.boxesHist}
            />
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <SlotCard title="排位数据页" slot={res?.rankSlot} />
            <SlotCard title="历史段位勋章墙" slot={res?.histSlot} />
          </div>

          <div className="space-y-2 border-t border-line pt-3">
            <div className="text-xs text-muted">记一条判决（不动审核状态，只进训练集）</div>
            <textarea
              value={note}
              onChange={(e) => setNote(e.target.value)}
              rows={2}
              placeholder="人话理由，例如：缺勋章墙，历史段位没有证据"
              className="w-full border border-line bg-void px-2 py-1.5 text-xs"
            />
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[10px] text-muted">机器评判</span>
              <MiniBtn
                onClick={() => {
                  const v = ocr === "ok" ? "" : "ok";
                  setOcr(v);
                  vote.mutate({ decision: "", ocr: v });
                }}
                label="同意"
                tone={ocr === "ok" ? "ok" : "plain"}
              />
              <MiniBtn
                onClick={() => {
                  const v = ocr === "wrong" ? "" : "wrong";
                  setOcr(v);
                  vote.mutate({ decision: "", ocr: v });
                }}
                label="错误"
                tone={ocr === "wrong" ? "bad" : "plain"}
              />
              <span className="ml-3 text-[10px] text-muted">人判</span>
              <MiniBtn onClick={() => vote.mutate({ decision: "approved", ocr })} label="通过" tone="ok" />
              <MiniBtn onClick={() => vote.mutate({ decision: "rejected", ocr })} label="驳回" tone="bad" />
            </div>
          </div>

          {(detail?.verdicts?.length ?? 0) > 0 && (
            <div className="space-y-1 border-t border-line pt-3">
              <div className="text-xs text-muted">判决历史</div>
              {detail!.verdicts.map((v, i) => (
                <div key={i} className="flex gap-2 text-[11px] text-muted">
                  <span className="tabular-nums">{new Date(v.createdAt).toLocaleDateString("zh-CN")}</span>
                  <span>{v.decision}</span>
                  <span className="text-muted/60">{v.confidenceAt}%</span>
                  <span className="min-w-0 flex-1 truncate">{v.note}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

// ------------------------------------------------------------------ 训练页

/** 训练页：每轮随机抽 30 份提交，同样的两组按钮判一遍，判决带
 *  source='train' 落库。反馈环：训练判决 + 队列判决 → 训练导出 →
 *  review-lab 回放 → 改规则改词表。进页面自动抽一批，刷新抽取换 seed。 */
function TrainPanel({ stats, flash }: { stats?: Stats; flash: (m: string) => void }) {
  const qc = useQueryClient();
  const [seed, setSeed] = useState<number>(() => Date.now() % 1_000_000_000);
  const [marks, setMarks] = useState<Record<string, { ocr?: string; dec?: string }>>({});
  const draw = useQuery({
    queryKey: ["preaudit-train", seed],
    queryFn: () => api.get<{ items: QueueRow[]; seed: number; n: number }>(`/admin/preaudit/train/draw?seed=${seed}&n=30`),
  });
  const vote = useMutation({
    mutationFn: (vars: { userId: string; ocr: string; dec: string }) =>
      api.post(`/admin/preaudit/${vars.userId}/verdict`, {
        preauditDecision: vars.dec,
        preauditOcr: vars.ocr,
        source: "train",
      }),
    onSuccess: (_v, vars) => {
      setMarks((m) => ({
        ...m,
        [vars.userId]: { ...m[vars.userId], ocr: vars.ocr || undefined, dec: vars.dec || undefined },
      }));
      void qc.invalidateQueries({ queryKey: ["preaudit"] });
    },
    onError: (e) => flash(apiError(e)),
  });

  const items: QueueRow[] = draw.data?.items ?? [];
  const answered = items.filter((r) => {
    const m = marks[r.userId];
    return m && (m.ocr || m.dec);
  }).length;
  const ocrTotal = items.filter((r) => marks[r.userId]?.ocr).length;
  const ocrWrong = items.filter((r) => marks[r.userId]?.ocr === "wrong").length;

  return (
    <Panel>
      <PanelHead
        title="训练 · 随机 30 份"
        hint={
          items.length
            ? `本轮 ${answered}/${items.length} · 机器错 ${ocrWrong}/${ocrTotal} · 累计 train 判决 ${stats?.trainTotal ?? 0}（错 ${stats?.trainOcrWrong ?? 0} / 驳回 ${stats?.trainRejected ?? 0}）`
            : "进页面自动抽一批；「刷新抽取」换一批"
        }
        actions={
          <Toolbar>
            <MiniBtn
              onClick={() => {
                setMarks({});
                setSeed(Date.now() % 1_000_000_000);
              }}
              label="刷新抽取"
              tone="plain"
            />
          </Toolbar>
        }
      />
      {draw.isPending ? (
        <div className="p-6 text-xs text-muted">抽取中…</div>
      ) : draw.isError ? (
        <ErrorBlock title="训练批没加载出来" message={apiError(draw.error)} onRetry={() => void draw.refetch()} />
      ) : items.length === 0 ? (
        <EmptyBlock title="抽不到人" hint="先跑一轮预审批再回来" />
      ) : (
        <div className="grid gap-3 p-4 sm:grid-cols-2 xl:grid-cols-3">
          {items.map((r) => {
            const m = marks[r.userId] ?? {};
            const ocr = m.ocr ?? r.verdict?.ocrVerdict ?? "";
            const dec = m.dec ?? r.verdict?.decision ?? "";
            const tm = TIER_META[(r.tier as keyof typeof TIER_META) ?? "manual"] ?? TIER_META.manual;
            return (
              <div key={r.userId} className="border border-line bg-void/40">
                <div className="flex items-center justify-between gap-2 border-b border-line px-3 py-2">
                  <div className="min-w-0">
                    <div className="truncate text-xs font-medium text-fg">{r.username}</div>
                    <div className="truncate text-[10px] text-muted">{r.eaId || r.qq || r.userId.slice(0, 8)}</div>
                  </div>
                  <span
                    className={cn("shrink-0 border px-1.5 py-0.5 text-[10px] leading-none", tm.cls)}
                    title={`置信度 ${r.confidence} · 仅同档内排序用`}
                  >
                    {r.tierLabel || tm.label}
                  </span>
                </div>
                <div className="grid grid-cols-2 gap-1 p-2">
                  <img
                    src={shotURL(r, "rank")}
                    alt="排位数据页"
                    loading="lazy"
                    className="h-44 w-full border border-line bg-void object-contain"
                  />
                  <img
                    src={shotURL(r, "hist")}
                    alt="勋章墙"
                    loading="lazy"
                    className="h-44 w-full border border-line bg-void object-contain"
                  />
                </div>
                {reasonLines(r).length > 0 && (
                  <ul className="space-y-0.5 border-t border-line px-3 py-1.5">
                    {reasonLines(r).slice(0, 2).map((t) => (
                      <li key={t} className="flex gap-1 text-[11px] leading-snug text-muted">
                        <span className="shrink-0 text-muted/50">·</span>
                        <span className="min-w-0">{t}</span>
                      </li>
                    ))}
                  </ul>
                )}
                <div className="flex items-center justify-between gap-1 border-t border-line px-2 py-2">
                  <div className="flex gap-1">
                    <MiniBtn
                      onClick={() => vote.mutate({ userId: r.userId, ocr: ocr === "ok" ? "" : "ok", dec })}
                      label="同意"
                      tone={ocr === "ok" ? "ok" : "plain"}
                    />
                    <MiniBtn
                      onClick={() => vote.mutate({ userId: r.userId, ocr: ocr === "wrong" ? "" : "wrong", dec })}
                      label="错误"
                      tone={ocr === "wrong" ? "bad" : "plain"}
                    />
                  </div>
                  <div className="flex gap-1">
                    <MiniBtn
                      onClick={() => vote.mutate({ userId: r.userId, ocr, dec: dec === "approved" ? "" : "approved" })}
                      label="通过"
                      tone={dec === "approved" ? "ok" : "plain"}
                    />
                    <MiniBtn
                      onClick={() => vote.mutate({ userId: r.userId, ocr, dec: dec === "rejected" ? "" : "rejected" })}
                      label="驳回"
                      tone={dec === "rejected" ? "bad" : "plain"}
                    />
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </Panel>
  );
}

/** 判型结果的中文。no-ocr 是波 P117.1 新加的：sidecar 没回话的槽
 *  以前跟「图里真没字」一样落到 empty，两条 empty 又撞中「两槽都判不出型」
 *  硬规则，sidecar 一挂整库压 manual。分开之后这里能直接读出来是哪种。 */
const KIND_LABEL: Record<string, string> = {
  "badge-wall": "勋章墙",
  career: "生涯数据页",
  "crop-guess": "裁切猜测",
  "no-ocr": "OCR 无输出",
  empty: "判不出型",
  other: "其他",
};

function SlotCard({ title, slot }: { title: string; slot?: PreauditResult["rankSlot"] }) {
  if (!slot) {
    return (
      <div className="border border-line bg-void/40 p-3 text-xs text-muted">{title}：无</div>
    );
  }
  return (
    <div className="space-y-1.5 border border-line bg-void/40 p-3">
      <div className="flex items-center justify-between">
        <span className="text-xs">{title}</span>
        <span className="text-[10px] text-muted tabular-nums">
          {slot.width}×{slot.height} · {slot.nLines} 行
        </span>
      </div>
      <div className="flex flex-wrap gap-1 text-[10px]">
        <Chip>{KIND_LABEL[slot.kind] ?? slot.kind}</Chip>
        {slot.season > 0 && <Chip>赛季 {slot.season}</Chip>}
        {slot.mode && <Chip>模式 {slot.mode}</Chip>}
        {slot.isRanked ? <Chip tone="ok">排位</Chip> : <Chip tone="warn">非排位</Chip>}
      </div>
      <details className="text-[11px]">
        <summary className="cursor-pointer text-muted">投票与 OCR 行</summary>
        <div className="mt-1 flex flex-wrap gap-1">
          {Object.entries(slot.votes ?? {}).map(([k, v]) => (
            <span key={k} className="border border-line px-1 py-0.5 text-[10px] text-muted">
              {k} {v}
            </span>
          ))}
        </div>
        <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-all text-[10px] leading-snug text-muted/80">
          {slot.lines?.join("\n")}
        </pre>
      </details>
    </div>
  );
}

function Chip({ children, tone }: { children: React.ReactNode; tone?: "ok" | "warn" }) {
  return (
    <span
      className={cn(
        "border px-1.5 py-0.5",
        tone === "ok"
          ? "border-emerald-500/40 text-emerald-300"
          : tone === "warn"
            ? "border-amber-500/40 text-amber-300"
            : "border-line text-muted",
      )}
    >
      {children}
    </span>
  );
}

// ------------------------------------------------------------------ 设置

interface RuleDoc {
  key: string;
  text: string;
  evidence: string;
  tier: string;
}
interface SettingsResp {
  settings: Record<string, string | number | string[]>;
  defaults: Record<string, string | number | string[]>;
  rules: RuleDoc[];
}
interface KeyRow {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  revokedAt?: string;
  lastUsed?: string;
  useCount: number;
}
interface Stats {
  total: number;
  byTier: Record<string, number>;
  byConf: Record<string, number>;
  dup: number;
  ruleHits: number;
  verdicts: number;
  agreement: number;
  autoBad: number;
  autoTotal: number;
  manualBad: number;
  manualTotal: number;
  trainTotal: number;
  trainOcrOk: number;
  trainOcrWrong: number;
  trainApproved: number;
  trainRejected: number;
  engineVersion: string;
  computedAt: string;
}

/** 「实测错误率 57%」那种 hint 以前是写死的字符串——P122 改成活值。 */
function rateHint(bad: number | undefined, total: number | undefined, word: string): string {
  if (!total) return `实测${word} —`;
  return `实测${word} ${Math.round(((bad ?? 0) / total) * 100)}%（${bad ?? 0}/${total}）`;
}
interface RunReport {
  scanned: number;
  done: number;
  failed: number;
  skipped: number;
  duration: number;
}

/** 后台跑批的进度快照，对应后端 preaudit.JobState。 */
interface JobState {
  id: string;
  startedAt: string;
  elapsed: string;
  scanned: number;
  done: number;
  failed: number;
  finished: boolean;
  err?: string;
  last?: { user: string; tier: string; conf: number; dup?: string };
}

/** POST /admin/preaudit/run 的两种返回：同步给 RunReport，异步给 {async, job}。 */
type RunResp = Partial<RunReport> & { async?: boolean; job?: JobState };

interface DetailResp {
  result?: PreauditResult;
  verdicts: { decision: string; note: string; confidenceAt: number; createdAt: string }[];
}

const INT_FIELDS: [string, string, string][] = [
  ["autoMin", "auto 档阈值", "置信度 >= 此值判「可直接通过」。20 人实测 0 错时定 88"],
  ["fastMin", "fast 档阈值", ">= 此值判「略缩图扫一眼」。低于它就落 look"],
  ["dupHamMax", "同图 pHash 上限", "距离 <= 此值才算同图候选。超过 4 就开始误伤"],
  ["dupNccMin", "同图 NCC 下限", "且 NCC >= 此值才判同图"],
  ["dupIronNcc", "铁同图 NCC", ">= 此值标「铁同图」"],
  ["dupCapConf", "同图置信度封顶", "同图时置信度上限，防 100% 可通过"],
  ["seasonCur", "当前赛季", ""],
  ["seasonLast", "期望排位赛季", "rank 槽该是这个赛季的排位数据"],
  ["seasonMinValid", "赛季号有效下限", "小于此值当 OCR 噪声"],
  ["fewLines", "低信息行数", "OCR 行数少于它算信息不足"],
  ["tinySide", "小图短边", "短边小于它扣 10 分"],
  ["badgeNavN", "勋章墙导航词数", "命中 >= 此值算勋章墙侧边栏在"],
  ["penSplit", "扣分 · 投票分歧", ""],
  ["penFewLines", "扣分 · 行数少", ""],
  ["penTiny", "扣分 · 图小", ""],
  ["penSoloVote", "扣分 · 单一投票", ""],
  ["penSeasonOld", "扣分 · 赛季偏老", ""],
  ["penModeOdd", "扣分 · 模式非排位", ""],
  ["penNoSeason", "扣分 · 无赛季行", ""],
  ["penSeasonMis", "扣分 · 两槽赛季不一致", "落 look 不置顶 manual"],
  ["penNoSeasonR", "扣分 · rank 槽无赛季行", ""],
  ["penDup", "扣分 · 两槽同图", ""],
  ["penSwap", "扣分 · 双槽可互换", "5 例抽样全通过，只扣 4"],
  ["badgeNavN", "勋章墙导航词门槛", "命中 >= 此数才判勋章墙。真墙最少 11 个词"],
  ["ocrTimeout", "OCR 超时（秒）", "单张图。2560x1440 的拼接长图要 6 秒"],
  ["workers", "并发槽数", "同时打 sidecar 的图数。3 是实测 sidecar 单 worker 的甜点"],
];

const LIST_FIELDS: [string, string][] = [
  ["rankedFamily", "排位模式家族词（逗号分隔）"],
  ["navTokens", "勋章墙导航词"],
  ["careerHard", "生涯页硬词"],
  ["tpTokens", "第三方 app 词"],
  ["headers", "排位表头词"],
  ["careerTokens", "生涯页软词"],
  ["nonRankedModes", "非排位模式词（破译天机 / 诸神烙印）"],
];

const TEXT_FIELDS: [string, string][] = [
  ["ocrBase", "OCR sidecar 地址"],
  ["uploadDir", "uploads 目录"],
  ["counterRe", "N/N 计数器正则"],
];

function SettingsTab({
  resp,
  saving,
  onSave,
  flash,
}: {
  resp?: SettingsResp;
  saving: boolean;
  onSave: (body: Record<string, string>) => void;
  flash: (m: string) => void;
}) {
  const [draft, setDraft] = useState<Record<string, string>>({});

  useEffect(() => {
    if (!resp) return;
    const init: Record<string, string> = {};
    for (const [k, v] of Object.entries(resp.settings ?? {})) {
      init[k] = Array.isArray(v) ? v.join(",") : String(v);
    }
    setDraft(init);
  }, [resp]);

  if (!resp) return <div className="p-6 text-xs text-muted">载入设置…</div>;

  const get = (k: string) => draft[k] ?? "";
  const set = (k: string, v: string) => setDraft((d) => ({ ...d, [k]: v }));
  const isDirty = (k: string) => {
    const cur = get(k);
    const def = resp.defaults[k];
    const defStr = Array.isArray(def) ? def.join(",") : String(def ?? "");
    return cur !== defStr;
  };
  const reset = (k: string) => {
    const def = resp.defaults[k];
    set(k, Array.isArray(def) ? def.join(",") : String(def ?? ""));
  };
  const save = () => {
    const body: Record<string, string> = {};
    for (const k of Object.keys(draft)) {
      if (isDirty(k)) body[k] = draft[k];
    }
    if (Object.keys(body).length === 0) {
      flash("没有改动");
      return;
    }
    onSave(body);
  };

  return (
    <Panel>
      <PanelHead
        title="阈值与词表"
        hint="只存改过的键，缺的键落默认值 —— 加新字段不用迁老库"
        actions={
          <div className="flex gap-2">
          <button
            type="button"
            disabled={saving}
            onClick={save}
            className="inline-flex items-center gap-1.5 border border-ember/60 bg-ember/10 px-3 py-1.5 text-xs text-ember hover:bg-ember/20 disabled:opacity-50"
          >
            <Save className="h-3.5 w-3.5" />
            保存改动
            </button>
          </div>
        }
      />

      <div className="space-y-4 p-4">
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {INT_FIELDS.map(([k, label, hint]) => (
            <label key={k} className="block space-y-1">
              <span className="flex items-center gap-1 text-[11px] text-muted">
                {label}
                {isDirty(k) && (
                  <button
                    type="button"
                    onClick={() => reset(k)}
                    className="text-ember/70 hover:text-ember"
                    title="恢复默认"
                  >
                    <RotateCcw className="h-3 w-3" />
                  </button>
                )}
              </span>
              <input
                value={get(k)}
                onChange={(e) => set(k, e.target.value)}
                className={cn(
                  "w-full border bg-void px-2 py-1 text-xs tabular-nums",
                  isDirty(k) ? "border-ember/60" : "border-line",
                )}
              />
              {hint && <span className="block text-[10px] leading-snug text-muted/70">{hint}</span>}
            </label>
          ))}
        </div>

        <div className="border-t border-line pt-3">
          <div className="mb-2 text-xs text-muted">词表</div>
          <div className="space-y-2">
            {LIST_FIELDS.map(([k, label]) => (
              <label key={k} className="block space-y-1">
                <span className="text-[11px] text-muted">{label}</span>
                <textarea
                  value={get(k)}
                  onChange={(e) => set(k, e.target.value)}
                  rows={2}
                  className="w-full border border-line bg-void px-2 py-1 text-[11px] leading-snug"
                />
              </label>
            ))}
            {TEXT_FIELDS.map(([k, label]) => (
              <label key={k} className="block space-y-1">
                <span className="text-[11px] text-muted">{label}</span>
                <input
                  value={get(k)}
                  onChange={(e) => set(k, e.target.value)}
                  className="w-full border border-line bg-void px-2 py-1 text-[11px]"
                />
              </label>
            ))}
          </div>
        </div>

        {/* ---- 规则文档 ---- */}
        <div className="border-t border-line pt-3">
          <div className="mb-2 text-xs text-muted">规则清单与依据</div>
          <TableWrap>
            <THead>
              <TH>规则</TH>
              <TH>类型</TH>
              <TH>判定口径</TH>
              <TH>依据</TH>
            </THead>
            <tbody>
              {resp.rules.map((r) => (
                <TR key={r.key}>
                  <TD className="whitespace-nowrap text-xs">{r.key}</TD>
                  <TD>
                    <Chip tone={r.tier === "hard" ? "warn" : undefined}>{r.tier}</Chip>
                  </TD>
                  <TD className="text-[11px] text-muted">{r.text}</TD>
                  <TD className="text-[11px] text-muted/80">{r.evidence}</TD>
                </TR>
              ))}
            </tbody>
          </TableWrap>
        </div>
      </div>
    </Panel>
  );
}

// ------------------------------------------------------------------ 密钥

function KeysTab({
  rows,
  loading,
  onChanged,
  flash,
}: {
  rows: KeyRow[];
  loading: boolean;
  onChanged: () => void;
  flash: (m: string) => void;
}) {
  const [fresh, setFresh] = useState<string>("");
  const [name, setName] = useState("");
  const create = useMutation({
    mutationFn: (n: string) => api.post<{ plaintext: string }>("/admin/preaudit/keys", { name: n }),
    onSuccess: (r) => {
      setFresh(r.plaintext);
      setName("");
      onChanged();
    },
    onError: (e) => flash(apiError(e)),
  });
  const revoke = useMutation({
    mutationFn: (id: string) => api.post(`/admin/preaudit/keys/${id}/revoke`, {}),
    onSuccess: () => {
      flash("已吊销");
      onChanged();
    },
    onError: (e) => flash(apiError(e)),
  });

  return (
    <div className="space-y-4">
      <Panel>
        <PanelHead title="拉取密钥" hint="导出「人工判决 + 机器结论」的训练对" />
        <div className="flex flex-wrap items-end gap-2 border-b border-line p-4">
          <label className="flex-1 space-y-1">
            <span className="text-[11px] text-muted">备注名</span>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="留空自动填时间"
              className="w-full border border-line bg-void px-2 py-1 text-xs"
            />
          </label>
          <button
            type="button"
            disabled={create.isPending}
            onClick={() => create.mutate(name)}
            className="inline-flex items-center gap-1.5 border border-ember/60 bg-ember/10 px-3 py-1.5 text-xs text-ember hover:bg-ember/20 disabled:opacity-50"
          >
            <KeyRound className="h-3.5 w-3.5" />
            新建密钥
          </button>
        </div>

        {fresh && (
          <div className="space-y-2 border-b border-line bg-ember/5 p-4">
            <div className="flex items-center gap-2 text-[11px] text-ember">
              <Terminal className="h-3.5 w-3.5" />
              明文只出现这一次，复制走
            </div>
            <code className="block break-all border border-ember/40 bg-void px-2 py-1.5 text-[11px] text-fg">
              {fresh}
            </code>
            <pre className="overflow-x-auto border border-line bg-void px-2 py-1.5 text-[11px] leading-snug text-muted">
{`curl -H "X-Preaudit-Key: ${fresh.slice(0, 20)}…" \\
     "${location.origin}/api/v1/preaudit/training/export?limit=5000"

curl -s "${location.origin}/api/v1/preaudit/training/export?token=<上面的密钥}" \\
  | jq '.items[] | {userId, decision, note, confidence, tier, rules}'`}
            </pre>
          </div>
        )}

        {loading ? (
          <div className="p-6 text-xs text-muted">载入…</div>
        ) : rows.length === 0 ? (
          <EmptyBlock title="还没有密钥" hint="建一把，脚本就能拉训练数据" />
        ) : (
          <TableWrap>
            <THead>
              <TH>名称</TH>
              <TH>前缀</TH>
              <TH>权限</TH>
              <TH>用过</TH>
              <TH>状态</TH>
              <TH className="text-right">操作</TH>
            </THead>
            <tbody>
              {rows.map((k) => (
                <TR key={k.id}>
                  <TD className="text-xs">{k.name}</TD>
                  <TD>
                    <code className="text-[11px] text-muted">{k.prefix}…</code>
                  </TD>
                  <TD className="text-[11px] text-muted">{k.scopes?.join(" · ")}</TD>
                  <TD className="text-[11px] tabular-nums text-muted">
                    {k.useCount}
                    {k.lastUsed && (
                      <span className="ml-1 text-muted/60">
                        {new Date(k.lastUsed).toLocaleDateString("zh-CN")}
                      </span>
                    )}
                  </TD>
                  <TD>
                    {k.revokedAt ? (
                      <Chip tone="warn">已吊销</Chip>
                    ) : (
                      <Chip tone="ok">有效</Chip>
                    )}
                  </TD>
                  <TD className="text-right">
                    {!k.revokedAt && (
                      <MiniBtn onClick={() => revoke.mutate(k.id)} label="吊销" tone="bad" />
                    )}
                  </TD>
                </TR>
              ))}
            </tbody>
          </TableWrap>
        )}
      </Panel>
    </div>
  );
}