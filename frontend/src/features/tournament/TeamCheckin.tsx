import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Download, Undo2 } from "lucide-react";
import { toast } from "sonner";

import { TeamLogo } from "@/components/hud";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/form";
import { api } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/store/auth";
import type { TournamentCheckinView } from "@/lib/types";

/**
 * TeamCheckin 队伍签到墙（波 P137，合并自独立签到页）。
 * 名单从已确认报名现算；5 秒轮询同步其它设备的操作。
 * manage = 后台管理口径：多一个「清空签到」，撤销按钮给全部队伍。
 */
export function TeamCheckin({ tournamentId, manage = false }: { tournamentId: string; manage?: boolean }) {
  const queryClient = useQueryClient();
  const user = useAuthStore((s) => s.user);
  const [keyword, setKeyword] = useState("");
  const [filter, setFilter] = useState<"all" | "in" | "out">("all");
  const [confirmClear, setConfirmClear] = useState(false);

  const view = useQuery({
    queryKey: ["tournaments", tournamentId, "checkin"],
    queryFn: () => api.get<TournamentCheckinView>(`/tournaments/${tournamentId}/checkin`),
    refetchInterval: 5000,
  });

  const act = useMutation({
    mutationFn: (vars: { teamId: string; undo?: boolean }) =>
      api.post<TournamentCheckinView>(`/tournaments/${tournamentId}/checkin`, vars),
    onSuccess: (next) => {
      queryClient.setQueryData(["tournaments", tournamentId, "checkin"], next);
    },
    onError: (e) => toast.error((e as Error).message),
  });

  const clear = useMutation({
    mutationFn: () => api.del<TournamentCheckinView>(`/tournaments/${tournamentId}/checkin`),
    onSuccess: (next) => {
      queryClient.setQueryData(["tournaments", tournamentId, "checkin"], next);
      setConfirmClear(false);
      toast.success("签到已全部清空");
    },
    onError: (e) => toast.error((e as Error).message),
  });

  const data = view.data;
  const rows = useMemo(() => {
    const list = data?.rows ?? [];
    const kw = keyword.trim().toLowerCase();
    return list.filter((row) => {
      if (filter === "in" && !row.checkedIn) return false;
      if (filter === "out" && row.checkedIn) return false;
      if (kw && !row.name.toLowerCase().includes(kw) && !row.tag.toLowerCase().includes(kw)) return false;
      return true;
    });
  }, [data, keyword, filter]);

  const checkedInNames = (data?.rows ?? []).filter((r) => r.checkedIn);
  const uncheckedNames = (data?.rows ?? []).filter((r) => !r.checkedIn);
  const percent = data && data.total > 0 ? Math.round((data.checkedIn / data.total) * 100) : 0;

  function copyUnchecked() {
    if (uncheckedNames.length === 0) {
      toast.message("全都签到了");
      return;
    }
    void navigator.clipboard
      .writeText(uncheckedNames.map((r) => r.name).join("、"))
      .then(() => toast.success(`已复制 ${uncheckedNames.length} 支未签到队伍`))
      .catch(() => toast.error("复制失败"));
  }

  function exportCsv() {
    const list = data?.rows ?? [];
    const lines = ["序号,队伍,状态,签到时间"];
    list.forEach((row, i) => {
      const time = row.checkedInAt ? formatDateTime(row.checkedInAt).replace(/,/g, " ") : "";
      lines.push(`${i + 1},${row.name},${row.checkedIn ? "已签到" : "未签到"},${time}`);
    });
    const blob = new Blob(["\uFEFF" + lines.join("\n")], { type: "text/csv;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `签到-${data?.title ?? tournamentId}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  }

  if (view.isLoading) {
    return <p className="px-1 py-3 text-[13px] text-muted">加载签到名单…</p>;
  }
  if (view.isError) {
    return <p className="px-1 py-3 text-[13px] text-warning">{(view.error as Error).message}</p>;
  }
  if (!data || data.total === 0) {
    return <p className="px-1 py-3 text-[13px] text-muted">还没有已确认报名的队伍——名单跟着报名走。</p>;
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="min-w-40 flex-1">
          <div className="flex items-baseline justify-between text-[12px] text-muted">
            <span>
              已签到 <strong className="tabular-nums text-ink">{data.checkedIn}</strong> / {data.total}
            </span>
            <span className="font-mono tabular-nums">{percent}%</span>
          </div>
          <div className="mt-1 h-1.5 w-full overflow-hidden bg-panel-2">
            <div className="h-full bg-ember transition-all" style={{ width: `${percent}%` }} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {(["all", "in", "out"] as const).map((key) => (
            <Button
              key={key}
              type="button"
              size="sm"
              variant={filter === key ? "primary" : "ghost"}
              className="h-7 px-2.5 text-[12px]"
              onClick={() => setFilter(key)}
            >
              {key === "all" ? "全部" : key === "in" ? "已签到" : "未签到"}
            </Button>
          ))}
          <Input
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            placeholder="搜队伍"
            className="h-7 w-32 text-[12px]"
          />
          <Button type="button" size="sm" variant="ghost" className="h-7 px-2.5 text-[12px]" onClick={copyUnchecked}>
            <Copy className="h-3.5 w-3.5" /> 复制未签到
          </Button>
          <Button type="button" size="sm" variant="ghost" className="h-7 px-2.5 text-[12px]" onClick={exportCsv}>
            <Download className="h-3.5 w-3.5" /> 导出 CSV
          </Button>
          {manage && !confirmClear ? (
            <Button type="button" size="sm" variant="ghost" className="h-7 px-2.5 text-[12px] text-warning" onClick={() => setConfirmClear(true)}>
              清空签到
            </Button>
          ) : null}
          {manage && confirmClear ? (
            <>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 px-2.5 text-[12px] text-warning"
                disabled={clear.isPending}
                onClick={() => clear.mutate()}
              >
                {clear.isPending ? "清空中…" : "确认清空"}
              </Button>
              <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-[12px]" onClick={() => setConfirmClear(false)}>
                取消
              </Button>
            </>
          ) : null}
        </div>
      </div>

      <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {rows.map((row) => (
          <li
            key={row.teamId}
            className={cn(
              "flex items-center gap-2.5 border px-3 py-2.5",
              row.checkedIn ? "border-ember/50 bg-ember/[0.06]" : "border-line/60 bg-panel-2/40",
            )}
          >
            <TeamLogo src={row.logoUrl} name={row.name} size="sm" />
            <div className="min-w-0 flex-1">
              <p className="truncate text-[13px] font-medium text-ink">
                {row.name}
                {row.tag ? (
                  <span className="ml-1.5 font-mono text-[11px] uppercase tracking-[0.12em] text-muted">{row.tag}</span>
                ) : null}
              </p>
              <p className="text-[11px] text-muted">
                {row.roster} 人
                {row.checkedIn && row.checkedInAt ? ` · ${formatDateTime(row.checkedInAt)}` : ""}
              </p>
            </div>
            {row.checkedIn ? (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 shrink-0 px-2 text-[12px] text-muted"
                disabled={act.isPending || !user}
                title={user ? undefined : "登录后签到"}
                onClick={() => act.mutate({ teamId: row.teamId, undo: true })}
              >
                <Undo2 className="h-3.5 w-3.5" /> 撤销
              </Button>
            ) : (
              <Button
                type="button"
                size="sm"
                className="h-7 shrink-0 px-2.5 text-[12px]"
                disabled={act.isPending || !user}
                title={user ? undefined : "登录后签到"}
                onClick={() => act.mutate({ teamId: row.teamId })}
              >
                <Check className="h-3.5 w-3.5" /> 签到
              </Button>
            )}
          </li>
        ))}
      </ul>
      {rows.length === 0 ? <p className="px-1 py-2 text-[12px] text-muted">没有匹配的队伍</p> : null}
      {manage ? (
        <p className="px-1 text-[11px] text-muted">
          后台口径：队员签自己队，管理员签任何队；清空只清签到时间，不动名单。
          {checkedInNames.length > 0 ? ` 已签 ${checkedInNames.length} 支。` : ""}
        </p>
      ) : null}
    </div>
  );
}