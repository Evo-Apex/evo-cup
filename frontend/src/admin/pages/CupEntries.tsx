/**
 * 杯赛名单管理（波 P119）——合作赛事管线的第一屏。
 *
 * 链路：甲方回填我们的模板 CSV → 这里导入（cup_entries）→ 勾选批量开通
 * （建账号 + 建队 + 分配，前缀手动设置）→ 导出账号密码清单发回甲方。
 * 玩家那头的完善资料与报名在世界尽头杯页（/api/cup/me）。
 *
 * 列格式 v1 写死（队名/队标/队长昵称/队长联系/队员1-3），甲方格式
 * 反馈回来改后端 cupEntryColumns 映射即可，这一页不用动。
 */
import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Download, Loader2, Trash2, Upload, Wrench } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input, Label } from "@/components/ui/form";
import { api, apiDownload, apiUpload, qk } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { Pager } from "@/admin/components/Pager";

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
  ToolbarField,
} from "../components/AdminKit";

type CupPlayer = { nick: string; contact?: string };

type CupEntry = {
  id: string;
  eventKey: string;
  batchId: string;
  teamName: string;
  teamTag: string;
  captainNick: string;
  captainContact: string;
  players: CupPlayer[];
  status: "collected" | "provisioned" | "rejected";
  /** 波 P124：roster=甲方名单，self=站内报名。 */
  source?: string;
  builtTeamId: string;
  adminNote: string;
  createdAt: string;
};

type CupCredential = { username: string; password: string; nick: string; role: string };

type ProvisionOutcome = {
  entryId: string;
  teamName: string;
  status: string;
  reason?: string;
  credentials?: CupCredential[];
};

type CupImportResult = { total: number; imported: number; skipped: number; batchId: string; errors?: string[] };

const STATUS_META: Record<CupEntry["status"], { label: string; cls: string }> = {
  collected: { label: "待开通", cls: "border-amber-400/40 bg-amber-400/10 text-amber-300" },
  provisioned: { label: "已开通", cls: "border-emerald-400/40 bg-emerald-400/10 text-emerald-300" },
  rejected: { label: "已退回", cls: "border-rose-400/40 bg-rose-400/10 text-rose-300" },
};

function StatusChip({ status }: { status: CupEntry["status"] }) {
  const meta = STATUS_META[status] ?? { label: status, cls: "border-line text-muted" };
  return (
    <span className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] ${meta.cls}`}>
      {meta.label}
    </span>
  );
}

export default function CupEntries() {
  const qc = useQueryClient();
  const [status, setStatus] = useState("");
  const [source, setSource] = useState("");
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(50);
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [provOpen, setProvOpen] = useState(false);
  const [prefix, setPrefix] = useState("wc");
  const [password, setPassword] = useState("");
  const [confirmId, setConfirmId] = useState<string | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  const listQ = useQuery({
    queryKey: qk.admin("cup-entries", `${status}|${source}|${page}|${size}`),
    queryFn: () => api.get<{ items: CupEntry[]; total: number }>(`/admin/cup-entries?status=${status}&source=${source}&page=${page}&size=${size}`),
  });

  const entries = listQ.data?.items ?? [];
  const selectedIds = Object.keys(selected).filter((k) => selected[k]);

  const importMut = useMutation({
    mutationFn: (file: File) => apiUpload<CupImportResult>("/admin/cup-entries/import", file),
    onSuccess: (r) => {
      toast.success(`导入完成：新增 ${r.imported}，跳过 ${r.skipped}（共读 ${r.total} 行）`);
      if (r.errors?.length) toast.message("部分行有问题", { description: r.errors.slice(0, 5).join("；") });
      qc.invalidateQueries({ queryKey: qk.admin("cup-entries") });
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const provisionMut = useMutation({
    mutationFn: () =>
      api.post<{ total: number; done: number; skipped: number; results: ProvisionOutcome[] }>(
        "/admin/cup-entries/provision",
        { ids: selectedIds, prefix, password: password || undefined },
      ),
    onSuccess: (r) => {
      toast.success(`开通完成：成功 ${r.done}，跳过 ${r.skipped}`);
      setProvOpen(false);
      setSelected({});
      setPassword("");
      qc.invalidateQueries({ queryKey: qk.admin("cup-entries") });
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const delMut = useMutation({
    mutationFn: (id: string) => api.del(`/admin/cup-entries/${id}`),
    onSuccess: () => {
      toast.success("已删除");
      setConfirmId(null);
      qc.invalidateQueries({ queryKey: qk.admin("cup-entries") });
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const allChecked = entries.length > 0 && entries.every((e) => selected[e.id]);
  const toggleAll = () => {
    if (allChecked) setSelected({});
    else setSelected(Object.fromEntries(entries.map((e) => [e.id, true])));
  };

  return (
    <div className="space-y-4">
      <PageHeader
        eyebrow="合作赛事管线"
        title="杯赛名单"
        description="甲方回填的参赛名单：导入 → 批量开通账号战队 → 导出分发清单。格式 v1，甲方反馈后改列映射。"
      />

      <Panel>
        <Toolbar>
          <ToolbarField label="状态">
            <select
              value={status}
              onChange={(e) => {
                setStatus(e.target.value);
                setPage(1);
              }}
              className="h-8 rounded-md border border-line bg-panel px-2 text-xs"
            >
              <option value="">全部</option>
              <option value="collected">待开通</option>
              <option value="provisioned">已开通</option>
              <option value="rejected">已退回</option>
            </select>
          
          </ToolbarField>
          <ToolbarField label="来源">
            <select
              value={source}
              onChange={(e) => {
                setSource(e.target.value);
                setPage(1);
              }}
              className="h-8 rounded-md border border-line bg-panel px-2 text-xs"
            >
              <option value="">全部</option>
              <option value="roster">甲方名单</option>
              <option value="self">站内报名</option>
            </select>
          </ToolbarField>
          <div className="ml-auto flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => apiDownload("/admin/cup-entries/template.csv", "cup-entries-template.csv").catch((e) => toast.error(String(e.message)))}
            >
              <Download /> 模板
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => apiDownload("/admin/cup-entries/export.csv", "cup-entries-credentials.csv").catch((e) => toast.error(String(e.message)))}
            >
              <Download /> 分发清单
            </Button>
            <input
              ref={fileRef}
              type="file"
              accept=".csv,text/csv"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0];
                if (f) importMut.mutate(f);
                e.target.value = "";
              }}
            />
            <Button variant="outline" size="sm" disabled={importMut.isPending} onClick={() => fileRef.current?.click()}>
              {importMut.isPending ? <Loader2 className="animate-spin" /> : <Upload />} 导入 CSV
            </Button>
            <Button size="sm" disabled={selectedIds.length === 0} onClick={() => setProvOpen(true)}>
              <Wrench /> 开通（{selectedIds.length}）
            </Button>
          </div>
        </Toolbar>

        <TableWrap>
          <table className="w-full text-xs">
            <THead>
              <TR>
                <TH className="w-8">
                  <input type="checkbox" checked={allChecked} onChange={toggleAll} aria-label="全选" />
                </TH>
                <TH>队伍</TH>
                <TH>队长</TH>
                <TH>队员</TH>
                <TH>状态</TH>
                <TH>批次</TH>
                <TH>导入时间</TH>
                <TH className="w-16" />
              </TR>
            </THead>
            <tbody>
              {listQ.isPending && (
                <TR>
                  <TD colSpan={8} className="text-center text-muted">
                    加载中…
                  </TD>
                </TR>
              )}
              {listQ.isError && (
                <TR>
                  <TD colSpan={8}>
                    <ErrorBlock title="名单加载失败" message={(listQ.error as Error).message} onRetry={() => listQ.refetch()} />
                  </TD>
                </TR>
              )}
              {entries.length === 0 && !listQ.isPending && (
                <TR>
                  <TD colSpan={8}>
                    <EmptyBlock title="还没有名单" hint="下载模板发给甲方，回填后在这里导入。" />
                  </TD>
                </TR>
              )}
              {entries.map((e) => (
                <TR key={e.id}>
                  <TD>
                    <input
                      type="checkbox"
                      checked={!!selected[e.id]}
                      disabled={e.status === "provisioned"}
                      onChange={(ev) => setSelected((s) => ({ ...s, [e.id]: ev.target.checked }))}
                      aria-label={e.teamName}
                    />
                  </TD>
                  <TD>
                    <div className="font-medium text-ink">
                      {e.teamName}
                      {e.source === "self" && (
                        <span className="ml-1 rounded border border-sky-400/40 bg-sky-400/10 px-1 text-[10px] text-sky-500">站内</span>
                      )}
                    </div>
                    {e.teamTag && <div className="text-[11px] text-muted">tag {e.teamTag}</div>}
                  </TD>
                  <TD>
                    <div>{e.captainNick}</div>
                    {e.captainContact && <div className="text-[11px] text-muted">{e.captainContact}</div>}
                  </TD>
                  <TD>{(e.players ?? []).map((p) => p.nick).join("、") || "—"}</TD>
                  <TD>
                    <StatusChip status={e.status} />
                  </TD>
                  <TD className="font-mono text-[11px] text-muted">{e.batchId}</TD>
                  <TD className="text-muted">{formatDateTime(e.createdAt)}</TD>
                  <TD>
                    {confirmId === e.id ? (
                      <button
                        type="button"
                        className="text-rose-400 hover:underline"
                        disabled={delMut.isPending}
                        onClick={() => delMut.mutate(e.id)}
                      >
                        确认删除
                      </button>
                    ) : (
                      <button
                        type="button"
                        className="text-muted hover:text-rose-400"
                        onClick={() => {
                          setConfirmId(e.id);
                          setTimeout(() => setConfirmId((cur) => (cur === e.id ? null : cur)), 3000);
                        }}
                        aria-label="删除"
                      >
                        <Trash2 className="size-3.5" />
                      </button>
                    )}
                  </TD>
                </TR>
              ))}
            </tbody>
          </table>
        </TableWrap>
        <Pager
          total={listQ.data?.total ?? 0}
          page={page}
          pageSize={size}
          onPage={setPage}
          onPageSize={(s) => {
            setSize(s);
            setPage(1);
          }}
        />
      </Panel>

      <Dialog open={provOpen} onOpenChange={setProvOpen} title="批量开通">
        <div className="space-y-3">
          <p className="text-xs text-muted">
            已选 {selectedIds.length} 条。每条建「队长 + 队员」账号、建队并分配；队名撞车的条目跳过并给原因。
          </p>
          <div className="space-y-1">
            <Label htmlFor="cup-prefix">用户名前缀</Label>
            <Input
              id="cup-prefix"
              value={prefix}
              onChange={(e) => setPrefix(e.target.value.toLowerCase())}
              placeholder="wc"
              maxLength={10}
            />
            <p className="text-[11px] text-muted">账号形如 {prefix || "wc"}001、{prefix || "wc"}002…（2-10 位小写字母数字）</p>
          </div>
          <div className="space-y-1">
            <Label htmlFor="cup-pass">初始密码</Label>
            <Input
              id="cup-pass"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="留空 = 每账号随机 8 位数字"
              maxLength={64}
            />
            <p className="text-[11px] text-muted">手填须 ≥8 位；分发清单导出时带明文密码，发回甲方后由玩家自行修改。</p>
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="outline" size="sm" onClick={() => setProvOpen(false)}>
              取消
            </Button>
            <Button size="sm" disabled={provisionMut.isPending} onClick={() => provisionMut.mutate()}>
              {provisionMut.isPending ? <Loader2 className="animate-spin" /> : <Wrench />} 开始开通
            </Button>
          </div>
        </div>
      </Dialog>
    </div>
  );
}