import { useState } from "react";
import { Ban, Check } from "lucide-react";

import { PanelHead } from "@/admin/components/AdminKit";
import { LegendIcon } from "@/components/LegendIcon";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { manualIssue } from "./schedule";
import type { ApexLegend, ApexRound, BanReport } from "./types";
import "./ban.css";

interface BanProps {
  legends: ApexLegend[];
  round: ApexRound;
  report: BanReport | undefined;
  game: number;
  disabled: boolean;
  onChange: (round: ApexRound) => void;
}

// 对应站内 model.Legends 的本地剪影，三名英雄使用 Mobile 版文件。
function icon(legend?: ApexLegend) {
  if (!legend || !/^[A-Za-z ]+$/.test(legend.en)) return;
  const variant = ["gibraltar", "pathfinder", "wraith"].includes(legend.key) ? "_Mobile" : "";
  return legend.en.replaceAll(" ", "_") + variant + "_Icon.svg";
}

export function BanPanel({ legends, round, report, game, disabled, onChange }: BanProps) {
  const [confirm, setConfirm] = useState<{ action: "clear" | "auto"; snapshot: string } | null>(null);
  const catalog = new Map(legends.map((l) => [l.key, l]));
  const groups = new Map<string, ApexLegend[]>();
  for (const l of legends) {
    if (!groups.has(l.class)) groups.set(l.class, []);
    groups.get(l.class)!.push(l);
  }
  const name = (key: string) => catalog.get(key)?.name || key;
  const warnings = report?.warnings ?? [];
  const steps = report?.steps ?? [];
  const automatic =
    report?.canApply && !report.problem && !warnings.length && Array.isArray(report.bans) ? report.bans : null;
  const bans = round.manual ? (round.bans ?? []) : automatic;
  const selected = new Set(bans);
  const lastAvailable = legends.filter((l) => !selected.has(l.key)).length <= 1;
  const reason = round.reason ?? "";
  const length = [...reason.trim()].length;
  const issue = manualIssue(round);
  const snapshot = JSON.stringify([game, round, automatic]);
  const clearing = confirm?.action === "clear";
  const stale = confirm?.snapshot !== snapshot;

  function toggle(key: string) {
    if (disabled || !round.manual) return;
    const next = new Set(selected);
    if (next.has(key)) {
      if (selected.size === 1) {
        setConfirm({ action: "clear", snapshot });
        return;
      }
      next.delete(key);
    } else {
      if (lastAvailable) return;
      next.add(key);
    }
    onChange({ ...round, bans: [...next] });
  }

  return (
    <section className="apex-ban" aria-label={`第 ${game} 局英雄禁用`}>
      <PanelHead
        icon={Ban}
        title="英雄禁用"
        hint={`第 ${game} 局`}
        actions={
          <div className="apex-ban-modes" role="group" aria-label="禁用模式">
            <button
              type="button"
              aria-pressed={!round.manual}
              disabled={disabled}
              onClick={() => round.manual && setConfirm({ action: "auto", snapshot })}
            >
              自动 · ALGS Year 6
            </button>
            <button
              type="button"
              aria-pressed={round.manual}
              disabled={disabled}
              onClick={() =>
                !round.manual && onChange({ ...round, manual: true, bans: [...(automatic ?? [])], reason: "" })
              }
            >
              手动调整
            </button>
          </div>
        }
      />
      <div className="apex-ban-body">
        {automatic === null && (
          <div className="apex-ban-warning" role="alert">
            <strong>自动禁用暂不可推送。 </strong>
            {report?.problem || (!warnings.length && "请先补齐前面各局的成绩和英雄记录。")}
            {warnings.map((warning, i) => (
              <p key={i}>{warning}</p>
            ))}
          </div>
        )}
        {bans !== null && (
          <div className="apex-ban-result" role="status">
            <strong>{bans.length ? `禁用 ${bans.length} 名` : "本局无禁用"}</strong>
            {bans.map((key) => (
              <span key={key} className="apex-ban-tag">
                <LegendIcon icon={icon(catalog.get(key))} className="size-5" />
                {name(key)}
              </span>
            ))}
            <span className="text-muted">
              {bans.length ? "推送时替换房间整份名单。" : "推送后将解除房间全部禁用。"}
            </span>
          </div>
        )}
        {steps.length > 0 && (
          <details className="apex-ban-log">
            <summary>ALGS Year 6 判定过程 · {steps.length} 步</summary>
            {(round.manual || automatic === null) && (
              <p className="text-muted">
                自动计算仅供核对。参考名单为{(report?.bans ?? []).map(name).join("、") || "空"}。
              </p>
            )}
            <ol>
              {steps.map((step, index) => (
                <li key={index}>
                  <span>第 {step.game} 局后</span>
                  <strong>
                    {steps[index - 1]?.game === step.game ? "补禁" : "禁用"}
                    {name(step.key)}
                  </strong>
                  <span>
                    {step.count} 队选用 · {step.reason}
                  </span>
                  {step.freed && <span className="text-ion">该职业已无可选英雄，解禁{name(step.freed)}</span>}
                </li>
              ))}
            </ol>
          </details>
        )}
        {round.manual && (
          <>
            <div className="apex-ban-tools">
              <label>
                调整原因
                <input
                  type="text"
                  value={reason}
                  required
                  disabled={disabled}
                  aria-invalid={!!issue}
                  placeholder="如：裁判确认抽签结果"
                  autoComplete="off"
                  onChange={(e) => onChange({ ...round, reason: e.target.value })}
                />
                <span>{length} / 100</span>
              </label>
              <Button
                type="button"
                variant="danger"
                size="sm"
                disabled={disabled || !selected.size}
                onClick={() => setConfirm({ action: "clear", snapshot })}
              >
                清空本局禁用
              </Button>
            </div>
            {issue && <p className="text-ember-soft">{issue}，保存时会记录本次调整。</p>}
            {lastAvailable && <p className="text-ember-soft">至少保留一名可选英雄。</p>}
            <div className="apex-ban-groups">
              {[...groups].map(([group, items]) => (
                <div className="apex-ban-group" role="group" aria-label={group} key={group}>
                  <strong>{group}</strong>
                  <div>
                    {items.map((l) => (
                      <button
                        type="button"
                        key={l.key}
                        aria-pressed={selected.has(l.key)}
                        title={l.en}
                        disabled={disabled || (!selected.has(l.key) && lastAvailable)}
                        onClick={() => toggle(l.key)}
                      >
                        <LegendIcon icon={icon(l)} className="size-5" />
                        {l.name}
                        {selected.has(l.key) && <Check size={14} aria-hidden />}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </>
        )}
      </div>

      <Dialog
        open={!!confirm}
        onOpenChange={() => setConfirm(null)}
        title={clearing ? "清空本局禁用？" : "恢复自动禁用？"}
        footer={
          <>
            <Button type="button" variant="outline" onClick={() => setConfirm(null)}>
              取消
            </Button>
            <Button
              type="button"
              disabled={disabled || stale}
              onClick={() => {
                if (stale || disabled) return;
                setConfirm(null);
                onChange({ ...round, manual: clearing, bans: [], reason: clearing ? reason : "" });
              }}
            >
              {clearing ? "确认清空" : "恢复自动"}
            </Button>
          </>
        }
      >
        {stale
          ? "局次或禁用配置已变化，请关闭后重新核对。"
          : clearing
            ? `将清空第 ${game} 局的禁用草稿。推送到房间后，所有英雄都会解禁。`
            : `将删除第 ${game} 局的手动名单和调整原因。` +
              (automatic === null ? "当前资料不足，恢复自动后暂时无法推送禁用。" : "本局将重新采用自动结果。")}
      </Dialog>
    </section>
  );
}
