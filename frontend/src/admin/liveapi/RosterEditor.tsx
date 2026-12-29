import { useRef, useState } from "react";
import { ChevronRight, MapPinned, RefreshCw, Shuffle } from "lucide-react";

import { EmptyBlock, PanelHead } from "@/admin/components/AdminKit";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { currentSpot, fillMissing, moveTeam, pickSpot, previewSync, rowErrors, slotNumbers } from "./roster";
import type { ApexMap, ApexSlot, RosterTeam } from "./types";
import "./roster.css";

interface RosterProps {
  map: ApexMap;
  slots: ApexSlot[];
  roster: RosterTeam[];
  disabled: boolean;
  siteOnly?: boolean;
  onChange: (slots: ApexSlot[]) => void;
}

const twoDigits = (n: number) => String(n).padStart(2, "0");

export function RosterEditor({ map, slots, roster, disabled, siteOnly = false, onChange }: RosterProps) {
  const [selected, setSelected] = useState("");
  const [review, setReview] = useState<string | null>(null);
  const sheet = useRef<HTMLDivElement>(null);
  if (!slots.length)
    return (
      <EmptyBlock
        title="暂无正选队伍"
        hint={siteOnly ? "确定参赛名单后，即可核对队号和短名。" : "确定参赛名单后，即可安排队号和落点。"}
      />
    );

  const ordered = [...slots].sort((a, b) => a.slot - b.slot);
  const active = ordered.find((t) => t.teamId === selected) ?? ordered[0];
  const teams = new Map(roster.map((t) => [t.teamId, t]));
  const seats = new Map(slots.map((t) => [t.slot, t]));
  const spots = new Map(map.spots.map((s) => [s.id, s]));
  const owners = new Map(slots.map((t) => [currentSpot(t, map), t]));
  const picked = currentSpot(active, map);
  const point = spots.get(picked);
  const label = (team: ApexSlot) => teams.get(team.teamId)?.name || team.name || "未命名";
  const spotLabel = (id: string) => {
    const s = spots.get(id);
    return s ? `${s.number} · ${s.name}` : id ? "无效落点" : "未选";
  };
  function isRandom(team: ApexSlot) {
    const site = teams.get(team.teamId);
    const id = currentSpot(team, map);
    return spots.has(id) && site?.picks?.[map.id] === id && site.random?.[map.id];
  }
  const count = map.spots.filter((s) => owners.has(s.id)).length;
  const canFill = slots.some((t) => !currentSpot(t, map)) && count < map.spots.length;
  const sync = siteOnly ? null : previewSync(slots, roster, map);
  const syncKey = sync
    ? JSON.stringify([map.playlist, ordered.map((t) => [t.teamId, t.slot, currentSpot(t, map)]), sync.changes])
    : "";
  const stale = review !== syncKey;

  function inspect(team: ApexSlot) {
    setSelected(team.teamId);
    // 仅滚动名单内部，保留地图上的焦点，方便连续核对。
    const list = sheet.current;
    const row = list?.querySelector<HTMLTableRowElement>(`tr[data-slot="${team.slot}"]`);
    if (!list || !row) return;
    const header = list.querySelector("thead")?.offsetHeight ?? 0;
    const top = row.getBoundingClientRect().top - list.getBoundingClientRect().top;
    if (top < header) list.scrollTop += top - header;
    else if (top + row.offsetHeight > list.clientHeight)
      list.scrollTop += top + row.offsetHeight - list.clientHeight;
  }

  function pick(team: ApexSlot, id: string) {
    if (siteOnly || disabled) return;
    setSelected(team.teamId);
    const next = pickSpot(slots, map, team.teamId, id);
    if (next !== slots) onChange(next);
  }

  return (
    <section className="apex-roster" aria-label="队号与落点">
      <PanelHead
        title="队号与落点"
        icon={MapPinned}
        hint={`已选 ${count} / ${slots.length} 队`}
        actions={
          sync && (
            <>
              <Button
                type="button"
                size="sm"
                variant="secondary"
                className="max-sm:min-h-11"
                disabled={disabled || !sync.changes.length}
                title={sync.changes.length ? "核对本图的站内选点" : "本图暂无需要同步的站内选点"}
                onClick={() => setReview(syncKey)}
              >
                <RefreshCw size={14} aria-hidden />
                同步站内选点{sync.changes.length ? `（${sync.changes.length}）` : ""}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ion"
                className="max-sm:min-h-11"
                disabled={disabled || !canFill}
                onClick={() => onChange(fillMissing(slots, map))}
              >
                <Shuffle size={14} aria-hidden />
                随机补齐
              </Button>
            </>
          )
        }
      />

      {siteOnly && (
        <p className="apex-roster-guide">
          点队号可换到空位或与另一队互换。推送短名用于游戏房间，限 1–16
          个字符。落点只读，点地图上的已分配编号可查看对应队伍。
        </p>
      )}

      <div className="apex-roster-layout">
        <div className="apex-roster-map">
          <div className="apex-roster-picker">
            <label>
              {siteOnly ? "查看队伍" : "选点队伍"}
              <select
                value={active.teamId}
                onChange={(e) => {
                  const id = e.target.value;
                  const team = slots.find((t) => t.teamId === id);
                  if (siteOnly && team) inspect(team);
                  else setSelected(id);
                }}
              >
                {ordered.map((t) => (
                  <option key={t.teamId} value={t.teamId}>
                    第 {t.slot} 队 · {label(t)}
                  </option>
                ))}
              </select>
            </label>
            {!siteOnly && (
              <button type="button" disabled={disabled || !picked} onClick={() => pick(active, "")}>
                清空本队落点
              </button>
            )}
          </div>
          <div
            className="apex-roster-board"
            role="group"
            aria-label={siteOnly ? `${map.name}落点，查看对应队伍` : `${map.name}第 ${active.slot} 队选点`}
          >
            <img src={`/assets/maps/real/${map.id}.webp`} alt={`${map.name}落点图`} draggable={false} />
            {map.spots.map((s) => {
              const owner = owners.get(s.id);
              const taken = owner && owner !== active;
              const title =
                `${spotLabel(s.id)} / ${s.en}` + (owner ? ` · 第 ${owner.slot} 队 ${label(owner)}` : "");
              return (
                <button
                  type="button"
                  key={s.id}
                  style={{ left: `${s.x}%`, top: `${s.y}%` }}
                  title={title}
                  aria-label={siteOnly ? `${title} · ${owner ? "查看队伍" : "未分配"}` : title}
                  aria-pressed={s.id === picked}
                  data-taken={siteOnly ? !owner : !!taken}
                  disabled={siteOnly ? !owner : disabled || !!taken}
                  onClick={() => {
                    if (siteOnly) {
                      if (owner) inspect(owner);
                    } else pick(active, s.id);
                  }}
                >
                  <b>{s.number}</b>
                  <span>{owner ? `第 ${owner.slot} 队` : s.name}</span>
                </button>
              );
            })}
          </div>
          <p className="apex-roster-selection" role="status">
            <strong>第 {active.slot} 队</strong>
            {point
              ? `${spotLabel(picked)} / ${point.en}`
              : siteOnly
                ? spotLabel(picked)
                : picked
                  ? "落点无效，请重选"
                  : "点击地图编号或从列表选择落点"}
          </p>
        </div>

        <div className="apex-roster-sheet">
          <div className="apex-roster-scroll" ref={sheet}>
            <table aria-label="房间队位、推送短名和落点">
              <thead>
                <tr>
                  <th>队号</th>
                  <th>报名队名</th>
                  <th>推送短名</th>
                  <th>本图落点</th>
                </tr>
              </thead>
              <tbody>
                {slotNumbers.map((slot) => {
                  const team = seats.get(slot);
                  if (!team)
                    return (
                      <tr key={`empty-${slot}`} className="apex-roster-empty">
                        <td>{twoDigits(slot)}</td>
                        <td colSpan={3}>空位</td>
                      </tr>
                    );
                  const errors = rowErrors(team, slots, map);
                  const selectedId = currentSpot(team, map);
                  const choose = () => setSelected(team.teamId);
                  return (
                    <tr key={team.teamId} data-active={team === active} data-slot={slot}>
                      <td>
                        <select
                          value={slot}
                          aria-label={`${label(team)}的队号`}
                          disabled={disabled}
                          aria-invalid={!!errors.slot}
                          onFocus={choose}
                          onChange={(e) => {
                            choose();
                            onChange(moveTeam(slots, team.teamId, Number(e.target.value)));
                          }}
                        >
                          {slotNumbers.map((n) => {
                            const target = seats.get(n);
                            return (
                              <option key={n} value={n}>
                                {twoDigits(n)}
                                {n === slot ? "" : target ? ` · 交换 ${label(target)}` : " · 移至空位"}
                              </option>
                            );
                          })}
                        </select>
                        {errors.slot && <small>{errors.slot}</small>}
                      </td>
                      <td>
                        <button
                          type="button"
                          aria-pressed={team === active}
                          onClick={choose}
                          title={label(team)}
                          aria-label={
                            siteOnly
                              ? `查看第 ${slot} 队 ${label(team)} 的落点`
                              : `为第 ${slot} 队 ${label(team)} 选点`
                          }
                        >
                          {team === active && <ChevronRight size={14} aria-hidden />}
                          <span>{label(team)}</span>
                        </button>
                      </td>
                      <td>
                        <span className="apex-roster-mobile-label">推送短名</span>
                        <input
                          aria-label={`第 ${slot} 队推送短名`}
                          value={team.name}
                          disabled={disabled}
                          aria-invalid={!!errors.name}
                          autoComplete="off"
                          spellCheck={false}
                          onFocus={choose}
                          onChange={(e) =>
                            onChange(slots.map((t) => (t === team ? { ...t, name: e.target.value } : t)))
                          }
                        />
                        {errors.name && <small>{errors.name}</small>}
                      </td>
                      <td>
                        <span className="apex-roster-mobile-label">本图落点</span>
                        {siteOnly ? (
                          <div className="apex-roster-spot">
                            {spotLabel(selectedId)}
                            {isRandom(team) && <span>系统分配</span>}
                          </div>
                        ) : (
                          <select
                            aria-label={`第 ${slot} 队落点`}
                            value={selectedId}
                            disabled={disabled}
                            aria-invalid={!!errors.spot}
                            onFocus={choose}
                            onChange={(e) => pick(team, e.target.value)}
                          >
                            <option value="">不分配</option>
                            {selectedId && !spots.has(selectedId) && (
                              <option value={selectedId} disabled>
                                无效落点
                              </option>
                            )}
                            {map.spots.map((s) => {
                              const owner = owners.get(s.id);
                              const taken = owner && owner !== team;
                              return (
                                <option key={s.id} value={s.id} disabled={!!taken}>
                                  {spotLabel(s.id)}
                                  {taken ? `（第 ${owner.slot} 队）` : ""}
                                </option>
                              );
                            })}
                          </select>
                        )}
                        {errors.spot && (
                          <small>{siteOnly && !spots.has(selectedId) ? "请核对站内选点" : errors.spot}</small>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      </div>
      {!siteOnly && (
        <p className="apex-roster-help">
          点报名队名可选队。改队号时，已有队伍会互换位置。短名限 1–16 个字符。随机补齐只分配本图未选点的队伍。
        </p>
      )}

      {sync && (
        <Dialog
          open={review !== null}
          onOpenChange={() => setReview(null)}
          title="同步站内选点"
          description={map.name}
          footer={
            <>
              <Button type="button" variant="outline" onClick={() => setReview(null)}>
                取消
              </Button>
              <Button
                type="button"
                disabled={disabled || stale || !!sync.error}
                onClick={() => {
                  onChange(sync.next);
                  setReview(null);
                }}
              >
                确认同步
              </Button>
            </>
          }
        >
          {stale ? (
            <p role="alert">名单或选点已变化，请关闭后重新核对。</p>
          ) : (
            <>
              <p className="text-sm text-muted">
                以下 {sync.changes.length} 队将采用站内选点。其余队伍和其他地图保持原样。
              </p>
              {sync.error && (
                <p role="alert" className="mt-2 text-sm text-ember-soft">
                  {sync.error}
                </p>
              )}
              <ul className="mt-3 divide-y divide-line text-sm">
                {sync.changes.map((c) => (
                  <li key={c.teamId} className="flex flex-wrap justify-between gap-x-3 py-2">
                    <span>第 {c.slot} 队</span>
                    <span>
                      {spotLabel(c.from)} → <strong className="text-ion">{spotLabel(c.to)}</strong>
                    </span>
                  </li>
                ))}
              </ul>
            </>
          )}
        </Dialog>
      )}
    </section>
  );
}
