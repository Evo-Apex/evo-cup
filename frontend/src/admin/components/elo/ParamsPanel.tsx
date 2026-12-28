import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, RotateCcw, Save, SlidersHorizontal } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Field, Input, Label } from "@/components/ui/form";
import { api } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";

import { ErrorBlock, Panel, PanelHead, SkeletonRows, Toolbar } from "../AdminKit";

import { ELO_SHARE_FIELDS, eloKeys, type EloSettingView } from "./shared";

/** 编辑态全用字符串，免得「0.」「-」这种半截输入把表单顶回 0。 */
type Draft = { shares: string[]; scalars: Record<string, string> };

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

function toDraft(setting: EloSettingView): Draft {
  return {
    shares: setting.shares.map((v) => String(v)),
    scalars: Object.fromEntries(
      ["globalShare", "indShare", "kpProtect", "kNew", "kMid", "kTop", "newGames", "topRating", "stepCap", "scale", "initRating"].map((key) => [
        key,
        String((setting as unknown as Record<string, number>)[key]),
      ]),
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
    updatedAt: "",
    updatedBy: "",
  };
}

/** ELO 参数：R4 标准 W1 的全部系数，改完下次重算生效，已落库的流水不回溯。 */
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
  const dirty = useMemo(() => (data && draft ? JSON.stringify(payload(draft)) !== JSON.stringify(payload(toDraft(data.setting))) : false), [data, draft]);

  const save = useMutation({
    mutationFn: () => api.put<{ setting: EloSettingView }>("/admin/elo/settings", payload(draft!)),
    onSuccess: (resp) => {
      setDraft(toDraft(resp.setting));
      void queryClient.invalidateQueries({ queryKey: eloKeys.all });
      toast.success("ELO 参数已保存，下次重算生效");
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : "保存失败"),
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

  return (
    <div className="space-y-4">
      <Panel>
        <PanelHead title="数据权重" icon={SlidersHorizontal} hint="七项合计须为 100" />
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
        <PanelHead title="结算系数" icon={SlidersHorizontal} hint="R4 标准 W1 默认值" />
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