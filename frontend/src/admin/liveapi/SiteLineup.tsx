import { useState } from "react";
import { ArrowUpRight, Download, Send } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { orderInfo } from "@/features/landing/meta";
import { currentSpot, rosterIssues } from "./roster";
import { matchingSlots, siteMaps, sitePlan, siteReviewKey, staleWarning } from "./lineup";
import type { ApexMap, EventData, LiveIndex, Plan, Room } from "./types";

type Props = {
  data: EventData;
  plan: Plan;
  index: LiveIndex;
  maps: ApexMap[];
  active?: ApexMap;
  room?: Room;
  busy: boolean;
  dirty: boolean;
  reason: string;
  setMap: (m: ApexMap) => void;
  load: () => Promise<EventData | undefined>;
  accept: (plan: Plan, edit: boolean) => void;
  push: () => void;
};

const label = (m: ApexMap, id: string) => {
  const point = m.spots.find((s) => s.id === id);
  return point ? point.number + " · " + point.name : id ? "未知落点" : "未选";
};

function ReviewTable({ snapshot, plan, maps }: { snapshot: EventData; plan: Plan; maps: ApexMap[] }) {
  const old = new Map(snapshot.plan.slots.map((t) => [t.teamId, t]));
  const registered = new Map(snapshot.roster.map((t) => [t.teamId, t]));
  const removed = snapshot.plan.slots.filter((t) => !registered.has(t.teamId));
  return (
    <>
      {removed.length > 0 && <p className="la-error">移出正选 · {removed.map((s) => s.name).join("、")}</p>}
      <p className="la-sheet-tip">左右滑动查看各图落点，左侧队号保持可见。</p>
      <div className="la-sheet-wrap" tabIndex={0} role="region" aria-label="各图选点对照">
        <table className="la-sheet">
          <thead>
            <tr>
              <th>队号</th>
              <th>报名队名</th>
              <th>推送短名</th>
              {maps.map((m) => (
                <th key={m.playlist}>{m.name}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {plan.slots.map((t) => {
              const team = registered.get(t.teamId);
              const prev = snapshot.plan.revision ? old.get(t.teamId) : undefined;
              return (
                <tr key={t.teamId}>
                  <th>{String(t.slot).padStart(2, "0")}</th>
                  <td>
                    {team?.name}
                    {!prev && snapshot.plan.revision > 0 && <small>新增正选</small>}
                  </td>
                  <td>
                    {prev && t.name !== prev.name && <del>{prev.name}</del>}
                    {t.name}
                  </td>
                  {maps.map((m) => {
                    const point = currentSpot(t, m);
                    const was = prev && currentSpot(prev, m);
                    return (
                      <td key={m.playlist} data-change={!!prev && point !== was}>
                        {prev && point !== was && <del>{label(m, was || "")}</del>}
                        {label(m, point)}
                        {team?.random?.[m.id] && <small>系统分配</small>}
                      </td>
                    );
                  })}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </>
  );
}

export function SiteLineup({
  data,
  plan,
  index,
  maps,
  active,
  room,
  busy,
  dirty,
  reason,
  setMap,
  load,
  accept,
  push,
}: Props) {
  const [snapshot, setSnapshot] = useState<EventData>();
  const landing = data.landing;
  const review = snapshot && sitePlan(snapshot);
  const checkedMaps = snapshot ? siteMaps(snapshot, index.maps) : [];
  const stale = !!snapshot && siteReviewKey(data) !== siteReviewKey(snapshot);
  const issue = review && checkedMaps.flatMap((m) => rosterIssues(review.slots, m))[0];
  const match = active && room?.settings.playlistName === active.playlist;
  const count = active ? matchingSlots(plan, active, room) : 0;
  const warning = active ? staleWarning(plan, active, room) : "";
  const canRead = !busy && !dirty && landing?.mode === "draft";
  const showSubmit = !!review && !stale && !busy && !dirty;
  const total = data.roster.length;
  const invalid = snapshot && snapshot.roster.length > 20;
  async function open() {
    const latest = await load();
    if (latest?.id === data.id) setSnapshot(latest);
  }
  return (
    <section className="la-panel la-site" aria-label="站内选点同步">
      <div className="la-row">
        <h2>站内选点</h2>
        {landing?.mode === "draft" && (
          <>
            <span className="la-subtle">
              {orderInfo(landing.order).label} · {landing.done ? "已结束" : "待完成"} · {total} 支正选
            </span>
            <a href={"/tournaments/" + data.id + "#landing"} target="_blank" rel="noopener noreferrer">
              选手页面
              <ArrowUpRight size={14} />
            </a>
            <Button
              size="sm"
              className="la-right"
              variant={plan.revision && plan.source === data.source ? "secondary" : "primary"}
              disabled={!canRead}
              onClick={open}
            >
              <Download size={15} />
              读取站内选点
            </Button>
          </>
        )}
      </div>
      {maps.length > 0 && (
        <div className="la-map-tabs" role="group" aria-label="预览推送地图">
          {maps.map((m) => {
            const filled = data.roster.filter((t) => t.picks[m.id]).length;
            return (
              <button
                type="button"
                key={m.playlist}
                aria-pressed={active?.playlist === m.playlist}
                onClick={() => setMap(m)}
                disabled={busy}
              >
                <span>{m.name}</span>
                <span>
                  {filled}/{total} 队 {room?.settings.playlistName === m.playlist && <b>大厅</b>}
                </span>
              </button>
            );
          })}
        </div>
      )}
      <div className="la-apply">
        <div>
          <strong>
            {active?.name || "当前地图"}
            {match && (
              <span>
                {" "}
                · 读回一致 {count}/{plan.slots.length} 队
              </span>
            )}
          </strong>
          <span>仅更新已分配队位的队名和落点。推送前请核实选手座位，暂停其他平台写入。</span>
          {warning && (
            <small className="la-error" role="alert">
              {warning}
            </small>
          )}
          {reason && <small role="status">{reason}</small>}
        </div>
        <Button disabled={busy || !!reason || !match} onClick={push}>
          <Send size={15} />
          推送队名与落点
        </Button>
      </div>
      <Dialog
        open={!!snapshot}
        onOpenChange={(v) => {
          if (!v) setSnapshot(undefined);
        }}
        className="la-modal max-w-5xl"
        title="核对正选队伍和站内落点"
        description={snapshot?.title}
        footer={
          <>
            <Button variant="secondary" onClick={() => setSnapshot(undefined)}>
              关闭
            </Button>
            {review && (
              <>
                <Button
                  variant="outline"
                  disabled={!showSubmit}
                  onClick={() => {
                    setSnapshot(undefined);
                    accept(review, true);
                  }}
                >
                  调整队号或短名
                </Button>
                <Button
                  disabled={!showSubmit || !!issue}
                  onClick={() => {
                    setSnapshot(undefined);
                    accept(review, false);
                  }}
                >
                  确认并保存
                </Button>
              </>
            )}
          </>
        }
      >
        {snapshot &&
          (stale ? (
            <p className="la-error" role="alert">
              核对期间名单、选点或配置发生变化，请关闭后重新读取。
            </p>
          ) : !review ? (
            <p role="status">
              {invalid
                ? "正选人数超过 20 队，请先核对名单。"
                : !snapshot.landing?.done
                  ? "选点尚未结束，当前只更新进度。完成后请再次读取。"
                  : "正选或选点数据不完整，请核对本场赛事。"}
            </p>
          ) : (
            <>
              <p>
                请按选手实际入座的队号核对。首次按报名顺序排队，后续保留队号和人工短名。本场选点图会用站内结果覆盖，保存后仍需点推送。
              </p>
              {checkedMaps.filter((m) => m.id === "edistrict").length > 1 && (
                <p>电力区昼夜版本采用同一份站内选点。</p>
              )}
              {issue && (
                <p className="la-error" role="alert">
                  {issue}
                </p>
              )}
              <ReviewTable snapshot={snapshot} plan={review} maps={checkedMaps} />
            </>
          ))}
      </Dialog>
    </section>
  );
}
