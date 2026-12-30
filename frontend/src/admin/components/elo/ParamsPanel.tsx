import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, RefreshCcw, RotateCcw, Save, SlidersHorizontal } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Field, Input, Label } from "@/components/ui/form";
import { api } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";

import { ErrorBlock, Panel, PanelHead, SkeletonRows, Toolbar } from "../AdminKit";

import { ELO_SHARE8_FIELDS, ELO_SHARE_FIELDS, eloKeys, refreshElo, type EloSettingView } from "./shared";

/** 编辑态全用字符串，免得「0.」「-」这种半截输入把表单顶回 0。 */
type Draft = { shares: string[]; shares8: string[]; scalars: Record<string, string> };

const SCALAR_FIELDS: { key: string; label: string; hint: string }[] = [
  { key: "globalShare", label: "全场分位权重", hint: "六项数据 = 全场分位 × 它 + 逐局同队差值分位 × 其余" },
  { key: "indShare", label: "个人项权重", hint: "ΔR = 步长 × 它 × (P − 本人期望) + 步长 × 其余 × (S − 本队期望)" },
  { key: "kpProtect", label: "KP 保护分母", hint: "KP 分位按 n / (n + 它) 往 0.5 回拉，n 是出场局队伍击杀合计" },
  { key: "kNew", label: "新选手 K", hint: "累计局数没到阈值的人" },
  { key: "kMid", label: "中段 K", hint: "阈值以上、没到过顶段线" },
  { key: "kTop", label: "顶段 K", hint: "到过顶段线或当前分已在线上" },
  { key: "newGames", label: "新选手局数阈值", hint: "局数小于它算新选手" },
  { key: "topRating", label: "顶段分数线", hint: "分数到线就进顶段 K" },
  { key: "stepCap", label: "步长上限", hint: "单场 K × 局数的封顶" },
  { key: "scale", label: "量表尺度", hint: "分差多少 = 10 : 1 期望" },
  { key: "initRating", label: "起始分", hint: "新选手和没绑过的人的分数" },
];

/** v7.0 动态保底的标量（K 三档和量表尺度两版共用，不重复列）。 */
const V7_SCALAR_FIELDS: { key: string; label: string; hint: string }[] = [
  { key: "pRelative", label: "队内对比占比", hint: "每列分位 = 全场分位 × 其余 + 队内残差分位 × 它；KP 列不再相对化" },
  { key: "lam", label: "表现部分权重", hint: "ΔR = 步长 × (1−它) × (S−E) + 步长 × 它 × (P−E)" },
  { key: "floorTop", label: "保底队伍数", hint: "赛前序位 ≤ 它的队伍才有资格拿底线" },
  { key: "floorSlack", label: "最终序位放宽量", hint: "最终序位 ≤ 赛前序位 + 它才有底线" },
];

const SCALAR_KEYS = [
  "globalShare",
  "indShare",
  "kpProtect",
  "kNew",
  "kMid",
  "kTop",
  "newGames",
  "topRating",
  "stepCap",
  "scale",
  "initRating",
  "pRelative",
  "lam",
  "floorTop",
  "floorSlack",
];

function toDraft(setting: EloSettingView): Draft {
  return {
    shares: setting.shares.map((v) => String(v)),
    shares8: (setting.shares8 ?? []).map((v) => String(v)),
    scalars: Object.fromEntries(
      [
        ...SCALAR_KEYS.map((key) => [key, String((setting as unknown as Record<string, number>)[key] ?? 0)]),
        ["engine", setting.engine || "v7"],
      ].map(([key, value]) => [key, String(value)]),
    ),
  };
}

function payload(draft: Draft): EloSettingView {
  return {
    id: 1,
    shares: draft.shares.map((v) => Number(v) || 0),
    globalShare: Number(draft.scalars.globalShare) || 0,
    indShare: Number(draft.scalars.indShare) || 0,
    kpProtect: Number(draft.scalars.kpProtect) || 0,
    kNew: Number(draft.scalars.kNew) || 0,
    kMid: Number(draft.scalars.kMid) || 0,
    kTop: Number(draft.scalars.kTop) || 0,
    newGames: Number(draft.scalars.newGames) || 0,
    topRating: Number(draft.scalars.topRating) || 0,
    stepCap: Number(draft.scalars.stepCap) || 0,
    scale: Number(draft.scalars.scale) || 0,
    initRating: Number(draft.scalars.initRating) || 0,
    engine: draft.scalars.engine || "v7",
    shares8: draft.shares8.map((v) => Number(v) || 0),
    pRelative: Number(draft.scalars.pRelative) || 0,
    lam: Number(draft.scalars.lam) || 0,
    floorTop: Number(draft.scalars.floorTop) || 0,
    floorSlack: Number(draft.scalars.floorSlack) || 0,
    updatedAt: "",
    updatedBy: "",
  };
}

/** ELO 参数：R4 标准 W1 + v7.0 动态保底两版的全部系数，改完下次重算生效。 */
export function ParamsPanel() {
  const queryClient = useQueryClient();
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: eloKeys.settings,
    queryFn: () => api.get<{ setting: EloSettingView; defaults: EloSettingView }>("/admin/elo/settings"),
  });
  const [draft, setDraft] = useState<Draft | null>(null);
  useEffect(() => {
    if (data && !draft) setDraft(toDraft(data.setting));
  }, [data, draft]);

  const shareSum = useMemo(() => (draft ? draft.shares.reduce((sum, v) => sum + (Number(v) || 0), 0) : 0), [draft]);
  const share8Sum = useMemo(() => (draft ? draft.shares8.reduce((sum, v) => sum + (Number(v) || 0), 0) : 0), [draft]);
  const dirty = useMemo(
    () => (data && draft ? JSON.stringify(payload(draft)) !== JSON.stringify(payload(toDraft(data.setting))) : false),
    [data, draft],
  );

  const save = useMutation({
    mutationFn: () => api.put<{ setting: EloSettingView }>("/admin/elo/settings", payload(draft!)),
    onSuccess: (resp) => {
      setDraft(toDraft(resp.setting));
      refreshElo(queryClient);
      toast.success("ELO 参数已保存，点「重算全部 ELO」或导入一场生效");
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : "保存失败"),
  });

  const rebuild = useMutation({
    mutationFn: () => api.post<{ ok: boolean }>("/admin/elo/rebuild", {}),
    onSuccess: () => {
      refreshElo(queryClient);
      toast.success("全部 ELO 已从头重算");
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : "重算失败"),
  });

  if (isLoading) {
    return (
      <Panel>
        <PanelHead title="ELO 参数" icon={SlidersHorizontal} />
        <SkeletonRows rows={4} />
      </Panel>
    );
  }
  if (error || !data || !draft) {
    return (
      <Panel>
        <PanelHead title="ELO 参数" icon={SlidersHorizontal} />
        <ErrorBlock
          title="参数读不出来"
          message={error instanceof Error ? error.message : String(error ?? "")}
          onRetry={() => void refetch()}
        />
      </Panel>
    );
  }

  const set = (key: string, value: string) => setDraft({ ...draft, scalars: { ...draft.scalars, [key]: value } });
  const setShare = (index: number, value: string) =>
    setDraft({ ...draft, shares: draft.shares.map((v, i) => (i === index ? value : v)) });
  const setShare8 = (index: number, value: string) =>
    setDraft({ ...draft, shares8: draft.shares8.map((v, i) => (i === index ? value : v)) });

  return (
    <div className="space-y-4">
      <Panel>
        <PanelHead title="v7.0 动态保底（默认引擎）" icon={SlidersHorizontal} hint="离线包 EVO_Elo_v7.0 · 核心 v6.0.1 + 保底结算层" />
        <div className="grid grid-cols-2 gap-3 p-4 sm:grid-cols-4">
          <Field>
            <Label>结算引擎</Label>
            <select
              className="h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm"
              value={draft.scalars.engine}
              onChange={(event) => set("engine", event.target.value)}
            >
              <option value="v7">v7 · 动态保底（默认）</option>
              <option value="r4">R4 · 网站标准版（旧）</option>
            </select>
            <span className="mt-1 text-[11px] leading-4 text-muted">改完点「重算全部 ELO」整站换引擎</span>
          </Field>
          {V7_SCALAR_FIELDS.map((field) => (
            <Field key={field.key}>
              <Label>{field.label}</Label>
              <Input inputMode="decimal" value={draft.scalars[field.key] ?? ""} onChange={(event) => set(field.key, event.target.value)} />
              <span className="mt-1 text-[11px] leading-4 text-muted">{field.hint}</span>
            </Field>
          ))}
        </div>
        <div className="border-t px-4 pt-3">
          <div className="text-[13px] text-muted">八列数据权重（core601 口径，合计须为 100）</div>
          <div className="grid grid-cols-2 gap-3 py-3 sm:grid-cols-4 lg:grid-cols-8">
            {ELO_SHARE8_FIELDS.map((label, index) => (
              <Field key={label}>
                <Label>{label}</Label>
                <Input inputMode="decimal" value={draft.shares8[index] ?? ""} onChange={(event) => setShare8(index, event.target.value)} />
              </Field>
            ))}
          </div>
        </div>
        <Toolbar className="border-t px-4 py-2.5">
          <span className={cn("text-[13px]", Math.abs(share8Sum - 100) > 0.01 ? "text-red-400" : "text-muted")}>合计 {share8Sum.toFixed(2)} / 100</span>
          <div className="ml-auto flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={rebuild.isPending} onClick={() => setDraft(toDraft(data.defaults))}>
              <RotateCcw aria-hidden /> 填回默认
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={rebuild.isPending}
              onClick={() => {
                if (window.confirm("把全部 ELO 从头重算一遍？所有分数和流水都会按当前参数重建。")) rebuild.mutate();
              }}
            >
              {rebuild.isPending ? <Loader2 className="animate-spin" aria-hidden /> : <RefreshCcw aria-hidden />} 重算全部 ELO
            </Button>
            <Button size="sm" disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
              {save.isPending ? <Loader2 className="animate-spin" aria-hidden /> : <Save aria-hidden />} 保存
            </Button>
          </div>
        </Toolbar>
      </Panel>
      <Panel>
        <PanelHead title="数据权重" icon={SlidersHorizontal} hint="R4 引擎的七项，合计须为 100" />
        <div className="grid grid-cols-2 gap-3 p-4 sm:grid-cols-4 lg:grid-cols-7">
          {ELO_SHARE_FIELDS.map((label, index) => (
            <Field key={label}>
              <Label className="flex items-center justify-between">
                {label}
                {label === "KP" ? <span className="text-muted">参与率保护后</span> : null}
              </Label>
              <Input inputMode="decimal" value={draft.shares[index] ?? ""} onChange={(event) => setShare(index, event.target.value)} />
            </Field>
          ))}
        </div>
        <Toolbar className="border-t px-4 py-2.5">
          <span className={cn("text-[13px]", Math.abs(shareSum - 100) > 0.01 ? "text-red-400" : "text-muted")}>合计 {shareSum.toFixed(2)} / 100</span>
          <span className="ml-auto text-[13px] text-muted">
            最近保存 {data.setting.updatedAt ? formatDateTime(data.setting.updatedAt) : "—"}
            {data.setting.updatedBy ? ` · ${data.setting.updatedBy}` : ""}
          </span>
        </Toolbar>
      </Panel>
      <Panel>
        <PanelHead title="结算系数" icon={SlidersHorizontal} hint="两版共用 + R4 专属" />
        <div className="grid grid-cols-2 gap-3 p-4 sm:grid-cols-3 lg:grid-cols-4">
          {SCALAR_FIELDS.map((field) => (
            <Field key={field.key}>
              <Label>{field.label}</Label>
              <Input inputMode="decimal" value={draft.scalars[field.key] ?? ""} onChange={(event) => set(field.key, event.target.value)} />
              <span className="mt-1 text-[11px] leading-4 text-muted">{field.hint}</span>
            </Field>
          ))}
        </div>
        <Toolbar className="border-t px-4 py-2.5">
          <span className="text-[13px] text-muted">改完只影响下一次重算：导入、撤销、改分、绑定都会触发重算，历史流水不回溯。</span>
          <div className="ml-auto flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={!dirty || save.isPending} onClick={() => setDraft(toDraft(data.defaults))}>
              <RotateCcw aria-hidden /> 填回默认
            </Button>
            <Button size="sm" disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
              {save.isPending ? <Loader2 className="animate-spin" aria-hidden /> : <Save aria-hidden />} 保存
            </Button>
          </div>
        </Toolbar>
      </Panel>
    </div>
  );
}