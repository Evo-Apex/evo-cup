import { Check, Minus, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { repeatMaps, roundTemplate } from "./schedule";
import type { ApexMap, ApexRound, EventData } from "./types";

type Props = {
  data: EventData;
  rounds: ApexRound[];
  game: number;
  maps: ApexMap[];
  disabled: boolean;
  select: (n: number) => void;
  change: (rounds: ApexRound[], game: number) => void;
};

export function SchedulePanel({ data, rounds, game, maps, disabled, select, change }: Props) {
  const count = rounds.length;
  const round = rounds[game - 1];
  const curr = maps.find((m) => m.playlist === round.playlist);
  function preset(type: string) {
    if (!type) return;
    const total = type === "metal" ? 6 : Math.min(32, data.total || 6);
    const available = maps.filter((m) => rounds.some((r) => r.playlist === m.playlist));
    if (
      !window.confirm(
        "仅重排房间赛程，将替换当前地图顺序和人工禁用设置，保留队位与各图落点。赛事计分设置不变。继续吗？",
      )
    )
      return;
    const next =
      type === "open"
        ? [...rounds, roundTemplate(round.playlist)]
        : repeatMaps(available.length ? available : maps, total);
    change(next, type === "open" ? next.length : Math.min(game, next.length));
  }
  return (
    <section className="la-panel la-schedule" aria-label="局次和地图">
      <div className="la-row">
        <h2>赛程与地图</h2>
        <span className="la-subtle">
          {data.format === "match_point" ? "赛点制 · " + (data.threshold || 50) + " 分" : "积分制"} · {count} 局
        </span>
        <div className="la-actions la-right">
          <select
            className="la-select la-template"
            value=""
            disabled={disabled}
            onChange={(e) => preset(e.target.value)}
            aria-label="房间赛程预设"
          >
            <option value="">赛程预设</option>
            <option value="normal">常规赛 · 按赛事局数均分地图</option>
            <option value="metal">金属杯 · 6 局均分地图</option>
            <option value="open" disabled={count >= 32}>
              赛点制 · 追加当前地图一局
            </option>
          </select>
          <Button
            size="sm"
            variant="ghost"
            disabled={disabled || count <= 1 || count < data.next}
            onClick={() => {
              if (window.confirm("移除最后一局及该局的禁用设置？"))
                change(rounds.slice(0, -1), Math.min(game, count - 1));
            }}
          >
            <Minus size={14} />
            末局
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={disabled || count >= 32}
            onClick={() => change([...rounds, roundTemplate(round.playlist)], count + 1)}
          >
            <Plus size={14} />
            加一局
          </Button>
        </div>
      </div>
      <div className="la-rounds" aria-label="选择局次">
        {rounds.map((item, i) => {
          const m = maps.find((m) => m.playlist === item.playlist);
          return (
            <button
              type="button"
              key={i}
              aria-pressed={game === i + 1}
              disabled={disabled}
              onClick={() => select(i + 1)}
              style={
                m
                  ? {
                      backgroundImage:
                        "linear-gradient(95deg,rgba(10,14,21,.92),rgba(11,16,22,.42)),url(/assets/maps/real/" +
                        m.id +
                        ".webp)",
                    }
                  : undefined
              }
            >
              <span>
                第 {i + 1} 局 {i + 1 === data.next && <em>下一局</em>}
                {i + 1 < data.next && <Check size={14} aria-label="已录分" />}
              </span>
              <strong>{m?.name || "待核对"}</strong>
            </button>
          );
        })}
      </div>
      <div className="la-row">
        <label className="la-row">
          第 {game} 局地图
          <select
            className="la-select"
            value={curr?.playlist || ""}
            disabled={disabled}
            onChange={(e) =>
              change(
                rounds.map((r, i) => (i === game - 1 ? { ...r, playlist: e.target.value } : r)),
                game,
              )
            }
          >
            {!curr && <option value="">请选择可用地图</option>}
            {maps.map((m) => (
              <option key={m.playlist} value={m.playlist}>
                {m.name} · ALGS
              </option>
            ))}
          </select>
        </label>
        <span className="la-subtle">相同地图共用选点，电力区昼夜分开保存。</span>
      </div>
    </section>
  );
}
