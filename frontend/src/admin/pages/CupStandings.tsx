/**
 * 杯赛总积分榜 + 晋级操作（波 P121）。
 *
 * 上表是系列总积分榜：一个系列（tournaments.series）下所有场次各跑一遍
 * ComputeStandings，按队跨场累计积分/击杀/最佳名次，再和甲方名单单
 * （cup_entries）按 BuiltTeamID 对齐——没上场的队也占行，台账完整。
 * 下表是逐场视角：选一场赛事看它的单场积分榜，一键把前 4 标成保送。
 *
 * 晋级不建新表：阶段写在名单单上（advance_stage），玩家杯页出 chip。
 */
import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Trophy } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { api, qk } from "@/lib/api";

import {
  EmptyBlock,
  ErrorBlock,
  PageHeader,
  Panel,
  THead,
  TH,
  TR,
  TD,
  TableWrap,
  Toolbar,
} from "../components/AdminKit";

type CupTRow = {
  rank: number;
  teamId: string;
  name: string;
  tag: string;
  logoUrl: string;
  points: number;
  kills: number;
  rounds: number;
};

type CupTournamentStanding = {
  id: string;
  title: string;
  stage: string;
  status: string;
  startsAt: string;
  rounds: number;
  rows: CupTRow[];
};

type CupPerTournament = { tournamentId: string; title: string; rank: number; points: number; kills: number };

type CupSeriesRow = {
  rank: number;
  teamId: string;
  name: string;
  tag: string;
  logoUrl: string;
  points: number;
  kills: number;
  rounds: number;
  tournaments: number;
  bestRank: number;
  perTournament: CupPerTournament[];
  entryId: string;
  entryStatus: string;
  advanceStage: string;
  advancedAt?: string | null;
};

type CupSeriesStandings = {
  eventKey: string;
  tournaments: CupTournamentStanding[];
  rows: CupSeriesRow[];
  entryTotal: number;
  scoredTeams: number;
};

/** 阶段值 → 中文（与后端 service.CupAdvanceStages 一一对应）。 */
const STAGE_LABELS: Record<string, string> = {
  top4: "海选前4保送",
  wildcard16: "总榜前16补位",
  round2: "海选轮2",
  final40: "40强",
  groupAB: "A/B 分组",
  final20: "决赛20强",
};

function stageLabel(stage: string) {
  return STAGE_LABELS[stage] ?? stage;
}

function StageChip({ stage, muted }: { stage: string; muted?: boolean }) {
  if (!stage) {
    return <span className="text-[12px] text-muted">{muted ? "未晋级" : "—"}</span>;
  }
  return (
    <span className="inline-flex items-center rounded-full border border-cyan-400/40 bg-cyan-400/10 px-2 py-0.5 text-[11px] text-cyan-300">
      {stageLabel(stage)}
    </span>
  );
}

function TeamCell({ name, tag, logoUrl }: { name: string; tag: string; logoUrl: string }) {
  return (
    <div className="flex items-center gap-2">
      {logoUrl ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={logoUrl} alt="" className="size-6 rounded-full border border-line object-cover" />
      ) : (
        <span className="flex size-6 items-center justify-center rounded-full border border-line bg-surface-2 text-[10px] text-muted">
          {(tag || name || "?").slice(0, 2)}
        </span>
      )}
      <span className="truncate font-medium">{name || "—"}</span>
      {tag ? <span className="font-mono text-[11px] text-muted">[{tag}]</span> : null}
    </div>
  );
}

export default function CupStandings() {
  const qc = useQueryClient();
  const [tId, setTId] = useState<string>("");

  const q = useQuery({
    queryKey: qk.admin("cup-standings", "worlds-edge"),
    queryFn: () => api.get<CupSeriesStandings>("/admin/cup-standings?eventKey=worlds-edge"),
  });

  const view = q.data;
  const tournaments = view?.tournaments ?? [];
  const rows = view?.rows ?? [];

  // teamId → entryId：逐场表的「前四保送」按钮要用它把成绩行映射回名单单。
  const entryByTeam = useMemo(() => {
    const m = new Map<string, string>();
    for (const r of rows) if (r.entryId) m.set(r.teamId, r.entryId);
    return m;
  }, [rows]);

  const selected = tournaments.find((t) => t.id === tId) ?? tournaments[0] ?? null;

  const advanceMut = useMutation({
    mutationFn: (body: { ids: string[]; stage: string }) =>
      api.post<{ updated: number }>("/admin/cup-entries/advance", body),
    onSuccess: (r) => {
      toast.success(`已更新 ${r.updated} 条名单单`);
      qc.invalidateQueries({ queryKey: qk.admin("cup-standings") });
      qc.invalidateQueries({ queryKey: qk.admin("cup-entries") });
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const top4Mut = useMutation({
    mutationFn: (body: { ids: string[]; stage: string }) =>
      api.post<{ updated: number }>("/admin/cup-entries/advance", body),
    onSuccess: (r) => {
      toast.success(`保送标记完成：${r.updated} 队`);
      qc.invalidateQueries({ queryKey: qk.admin("cup-standings") });
    },
    onError: (e: Error) => toast.error(e.message),
  });

  if (q.isPending) {
    return (
      <div className="p-6">
        <PageHeader eyebrow="CUP" title="杯赛积分榜" description="系列总榜与逐场晋级操作" />
        <Panel>
          <div className="p-8 text-center text-sm text-muted">加载总积分榜…</div>
        </Panel>
      </div>
    );
  }
  if (q.isError || !view) {
    return (
      <div className="p-6">
        <PageHeader eyebrow="CUP" title="杯赛积分榜" description="系列总榜与逐场晋级操作" />
        <ErrorBlock
          title="总积分榜加载失败"
          message={(q.error as Error)?.message ?? "未知错误"}
          onRetry={() => q.refetch()}
        />
      </div>
    );
  }

  const top4Ids = (selected?.rows ?? [])
    .slice(0, 4)
    .map((r) => entryByTeam.get(r.teamId))
    .filter((x): x is string => Boolean(x));

  return (
    <div className="space-y-6 p-6">
      <PageHeader
        eyebrow="CUP"
        title="杯赛积分榜"
        description={`系列 ${view.eventKey} · ${view.tournaments.length} 场赛事 · 名单 ${view.entryTotal} 队 · 有成绩 ${view.scoredTeams} 队`}
      />

      {/* ── 总积分榜 ── */}
      <Panel>
        <div className="border-b border-line px-4 py-3 text-sm font-semibold">
          <span className="inline-flex items-center gap-2">
            <Trophy className="size-4 text-amber-300" /> 系列总积分榜
          </span>
          <span className="ml-2 text-[12px] font-normal text-muted">跨场累计，晋级阶段直接改</span>
        </div>
        {rows.length === 0 ? (
          <EmptyBlock title="还没有队伍" hint="先在杯赛名单里导入并开通队伍" />
        ) : (
          <TableWrap>
            <THead>
              <TR>
                <TH className="w-12">#</TH>
                <TH>战队</TH>
                <TH className="w-16 text-right">积分</TH>
                <TH className="w-16 text-right">击杀</TH>
                <TH className="w-16 text-right">局数</TH>
                <TH className="w-20 text-right">最佳</TH>
                <TH>逐场</TH>
                <TH className="w-44">晋级阶段</TH>
              </TR>
            </THead>
            <tbody>
              {rows.map((r) => (
                <TR key={r.teamId}>
                  <TD className="font-mono text-muted">{r.rank}</TD>
                  <TD>
                    <TeamCell name={r.name} tag={r.tag} logoUrl={r.logoUrl} />
                  </TD>
                  <TD className="text-right font-mono">{r.points}</TD>
                  <TD className="text-right font-mono">{r.kills}</TD>
                  <TD className="text-right font-mono">{r.rounds}</TD>
                  <TD className="text-right font-mono">{r.bestRank || "—"}</TD>
                  <TD>
                    <div className="flex max-w-[260px] flex-wrap gap-1">
                      {r.perTournament.length === 0 ? (
                        <span className="text-[12px] text-muted">未上场</span>
                      ) : (
                        r.perTournament.map((p) => (
                          <span
                            key={p.tournamentId}
                            title={`${p.title} · ${p.points} 分 ${p.kills} 杀`}
                            className="inline-flex items-center rounded border border-line bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-muted"
                          >
                            {p.rank}
                          </span>
                        ))
                      )}
                    </div>
                  </TD>
                  <TD>
                    {r.entryId ? (
                      <select
                        value={r.advanceStage}
                        disabled={advanceMut.isPending}
                        onChange={(e) => advanceMut.mutate({ ids: [r.entryId], stage: e.target.value })}
                        className="w-full rounded-md border border-line bg-surface-2 px-2 py-1 text-[12px] outline-none focus:border-cyan-400/50"
                      >
                        <option value="">未晋级</option>
                        {Object.entries(STAGE_LABELS).map(([v, label]) => (
                          <option key={v} value={v}>
                            {label}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <StageChip stage={r.advanceStage} muted />
                    )}
                  </TD>
                </TR>
              ))}
            </tbody>
          </TableWrap>
        )}
      </Panel>

      {/* ── 逐场 ── */}
      <Panel>
        <div className="flex flex-wrap items-center gap-3 border-b border-line px-4 py-3">
          <span className="text-sm font-semibold">逐场积分榜</span>
          <select
            value={selected?.id ?? ""}
            onChange={(e) => setTId(e.target.value)}
            className="rounded-md border border-line bg-surface-2 px-2 py-1 text-[12px] outline-none focus:border-cyan-400/50"
          >
            {tournaments.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
                {t.stage ? ` · ${t.stage}` : ""}
              </option>
            ))}
          </select>
          {selected ? (
            <>
              <span className="text-[12px] text-muted">
                {selected.rows.length} 队有成绩 · 已录 {selected.rounds} 轮
              </span>
              <Button
                size="sm"
                variant="outline"
                disabled={top4Ids.length === 0 || top4Mut.isPending}
                onClick={() => top4Mut.mutate({ ids: top4Ids, stage: "top4" })}
              >
                前四一键保送
              </Button>
            </>
          ) : null}
        </div>
        {!selected || selected.rows.length === 0 ? (
          <EmptyBlock title="这场还没有成绩" hint="裁判录分后这里出单场积分榜" />
        ) : (
          <TableWrap>
            <THead>
              <TR>
                <TH className="w-12">#</TH>
                <TH>战队</TH>
                <TH className="w-20 text-right">积分</TH>
                <TH className="w-20 text-right">击杀</TH>
                <TH className="w-20 text-right">局数</TH>
                <TH className="w-40">晋级</TH>
              </TR>
            </THead>
            <tbody>
              {selected.rows.map((r) => {
                const entryId = entryByTeam.get(r.teamId);
                const row = rows.find((x) => x.teamId === r.teamId);
                return (
                  <TR key={r.teamId}>
                    <TD className={`font-mono ${r.rank <= 4 ? "text-cyan-300" : "text-muted"}`}>{r.rank}</TD>
                    <TD>
                      <TeamCell name={r.name} tag={r.tag} logoUrl={r.logoUrl} />
                    </TD>
                    <TD className="text-right font-mono">{r.points}</TD>
                    <TD className="text-right font-mono">{r.kills}</TD>
                    <TD className="text-right font-mono">{r.rounds}</TD>
                    <TD>
                      {entryId ? (
                        <div className="flex items-center gap-2">
                          <StageChip stage={row?.advanceStage ?? ""} muted />
                          {row?.advanceStage !== "top4" ? (
                            <button
                              type="button"
                              disabled={top4Mut.isPending}
                              onClick={() => top4Mut.mutate({ ids: [entryId], stage: "top4" })}
                              className="rounded border border-line px-2 py-0.5 text-[11px] text-muted hover:border-cyan-400/50 hover:text-cyan-300"
                            >
                              保送
                            </button>
                          ) : null}
                        </div>
                      ) : (
                        <span className="text-[12px] text-muted">不在名单</span>
                      )}
                    </TD>
                  </TR>
                );
              })}
            </tbody>
          </TableWrap>
        )}
      </Panel>
    </div>
  );
}