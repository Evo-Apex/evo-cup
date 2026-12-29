import { ChevronDown } from "lucide-react";
import { memo } from "react";
import { Badge } from "@/components/ui/badge";
import type { LandingView } from "@/lib/types";
import { cn } from "@/lib/utils";
import { FINISH_LEAD, orderInfo, TIMEOUT_RULE } from "./meta";

const roundName = (i: number) => i === 0 ? "首轮" : `第 ${i + 1} 轮`;

/** 初始顺位由服务器确定。旧版只返回首轮名单，不从首轮推算后续轮次。 */
export const DraftProgress = memo(function DraftProgress({ view }: { view: LandingView }) {
  const rule = orderInfo(view.order);
  const teams = new Map(view.teams.map((t) => [t.teamId, t]));
  const mine = teams.get(view.myTeamId);
  const rounds = view.rounds?.length ? view.rounds : [view.teams.map((t) => t.teamId)];
  const positions = view.rosterHidden && !view.rounds?.length
    ? []
    : rounds.map((round) => round.indexOf(view.myTeamId) + 1);
  const picking = view.phase === "picking";
  const queue = picking ? view.upcoming : rounds[0];
  const next = queue.indexOf(view.myTeamId);
  const teamName = (id: string) => teams.get(id)?.name || "—";
  const mineStyle = (id: string) => id === view.myTeamId && "bg-ember/10 font-semibold text-ember";

  return (
    <div className="mb-3 min-w-0 divide-y divide-line border border-line bg-panel text-[13px]">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-2.5">
        <Badge tone="ember">{rule.label}</Badge>
        <span className="text-muted">{rule.hint}</span>
        {view.phase !== "done" && (
          <details className="group grow">
            <summary className="flex w-fit cursor-pointer list-none items-center gap-1 text-ink">
              每队 {view.seconds} 秒 · 超时规则
              <ChevronDown className="size-4 group-open:rotate-180" aria-hidden />
            </summary>
            <p className="mt-1.5 leading-relaxed text-muted">
              每轮可在一张尚未选过的地图上选一个落点。{TIMEOUT_RULE}
              选点队列结束或到开赛前 {FINISH_LEAD} 分钟时，未选的落点由系统随机分配。
            </p>
          </details>
        )}
      </div>
      {mine && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 bg-ember/5 px-3 py-2.5">
          <strong className="max-w-full truncate text-ink">本队 · {mine.name}</strong>
          <span className="font-semibold tabular-nums text-ember">
            已选 {view.maps.filter((map) => mine.picks[map.id]).length} / {view.maps.length} 张图
          </span>
          <span className="text-muted">
            {positions.map((n, i) => n ? `${roundName(i)}第 ${n} 位` : "").filter(Boolean).join(" · ")}
          </span>
          {picking && view.current !== mine.teamId && next >= 0 && (
            <span className="font-semibold text-ink">{next === 0 ? "下一次轮到本队" : `本队待选第 ${next + 1} 位`}</span>
          )}
        </div>
      )}
      {!view.rosterHidden && view.teams.length > 0 && (
        <details className="group">
          <summary className="flex min-h-11 cursor-pointer list-none items-center gap-3 px-3 py-2 text-ink">
            <strong className="shrink-0">{picking ? "待选顺序" : "首轮顺序"}</strong>
            <span className="min-w-0 flex-1 truncate text-muted">
              {queue.slice(0, 3).map(teamName).join(" → ") || "暂无后续队伍"}
              {queue.length > 3 && " …"}
            </span>
            <span className="flex shrink-0 items-center gap-1">
              <span className="group-open:hidden">完整顺位</span>
              <span className="hidden group-open:inline">收起</span>
              <ChevronDown className="size-4 group-open:rotate-180" aria-hidden />
            </span>
          </summary>
          <div className="space-y-2 px-3 pb-3">
            {picking && queue.length > 0 && (
              <>
                <p className="text-muted">以下按接下来的选点次数排列，超时和补选会改变顺序。</p>
                <ol aria-label="当前待选顺序" className="grid max-h-44 grid-cols-2 gap-px overflow-y-auto bg-line sm:grid-cols-3 xl:grid-cols-4">
                  {queue.map((id, i) => (
                    <li key={`${id}-${i}`} className="min-w-0 bg-panel">
                      <div className={cn("flex gap-2 px-2 py-1.5 text-ink", mineStyle(id))}>
                        <span className="font-mono tabular-nums text-muted">{i + 1}</span>
                        <span className="truncate" title={teamName(id)}>{teamName(id)}</span>
                      </div>
                    </li>
                  ))}
                </ol>
              </>
            )}
            <div className="max-h-72 overflow-auto border border-line">
              <table className={cn("w-full table-fixed text-left", rounds.length > 3 && "min-w-[26rem]")} aria-label="初始选点顺位">
                <thead className="sticky top-0 bg-panel-2 text-muted">
                  <tr>
                    <th className="w-14 px-2 py-2 font-medium">顺位</th>
                    {rounds.map((_, i) => <th key={i} className="px-2 py-2 font-medium">{roundName(i)}</th>)}
                  </tr>
                </thead>
                <tbody className="divide-y divide-line/60">
                  {rounds[0].map((_, rank) => (
                    <tr key={rank}>
                      <th scope="row" className="px-2 py-1.5 font-mono font-normal text-muted">{rank + 1}</th>
                      {rounds.map((round, i) => (
                        <td key={i} className={cn("truncate px-2 py-1.5 text-ink", mineStyle(round[rank]))} title={teamName(round[rank])}>
                          {teamName(round[rank])}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </details>
      )}
    </div>
  );
});
