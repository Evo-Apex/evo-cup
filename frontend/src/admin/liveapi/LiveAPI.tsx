import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { AlertTriangle, CheckCircle2, ChevronDown, Play, RefreshCw, Save } from "lucide-react";
import { useSelectedTournament } from "@/admin/components/tournamentSelection";
import { PageHeader } from "@/admin/components/AdminKit";
import { Button } from "@/components/ui/button";
import { api, ApiError } from "@/lib/api";
import { ClientPanel } from "./ClientPanel";
import { ConnectionSettings } from "./ConnectionSettings";
import { RoomStatus } from "./RoomStatus";
import { RosterEditor } from "./RosterEditor";
import { BanPanel } from "./BanPanel";
import { SchedulePanel } from "./SchedulePanel";
import { SiteLineup } from "./SiteLineup";
import { lineupProblem, siteMaps, staleWarning } from "./lineup";
import { mapLegend, manualIssue, normalizePlan, proposedBans, rosterChanges } from "./schedule";
import { currentSpot, rosterIssues } from "./roster";
import type { ApexClient, EventData, LiveIndex, Plan, RoomAction, RoomSession, Scope } from "./types";
import "./liveapi.css";

const base = "/admin/liveapi";
const modes = { off: "未启用", read: "只读", test: "单人测试", lineup: "仅队名与落点", live: "正式控房" };
const msg = (e: unknown) => (e instanceof Error ? e.message : "操作未完成，请重试。");

export default function LiveAPI() {
  const [params, setParams] = useSearchParams();
  const [selected, setSelected] = useSelectedTournament();
  const [clientID, setClientID] = useState("");
  const [draft, setDraft] = useState<Plan>();
  const [pinned, setPinned] = useState(0);
  const [preview, setPreview] = useState<{ event: string; observed?: string; playlist: string }>();
  const [working, setWorking] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const indexQuery = useQuery({
    queryKey: ["admin", "liveapi", "index"],
    queryFn: () => api.get<LiveIndex>(base),
    retry: false,
  });
  const index = indexQuery.data;
  const events = index?.events || [];
  const requested = params.get("event") || selected;
  const eventID =
    events.find((t) => t.id === requested)?.id ||
    events.find((t) => t.status === "ongoing")?.id ||
    events[0]?.id ||
    "";
  const eventQuery = useQuery({
    queryKey: ["admin", "liveapi", "event", eventID],
    queryFn: () => api.get<EventData>(base + "/events/" + eventID),
    enabled: !!eventID,
    retry: false,
    refetchInterval: draft ? false : 20000,
    refetchOnWindowFocus: !draft,
  });
  const data = eventQuery.data;
  const clientsQuery = useQuery({
    queryKey: ["admin", "liveapi", "clients"],
    queryFn: () => api.get<ApexClient[]>(base + "/clients"),
    enabled: !!index && index.mode !== "off",
    retry: false,
    refetchInterval: (q) =>
      q.state.error instanceof ApiError && q.state.error.status === 429
        ? 30000
        : q.state.data?.some((c) => c.session?.busy)
          ? 1250
          : 5000,
    gcTime: 0,
  });
  const clients = clientsQuery.data || [];
  const client =
    clients.find((c) => c.id === clientID) ||
    (!clientID ? clients.find((c) => !!eventID && c.session?.bound === eventID) || clients[0] : undefined);
  const session = client?.session;
  const plan = draft ?? data?.plan;
  const busy = !!working || !!session?.busy;
  const game = plan ? Math.min(plan.rounds.length, pinned || data?.next || 1) : 1;
  const round = plan?.rounds[game - 1];
  const map = index?.maps?.find((m) => m.playlist === round?.playlist);
  const report = data?.reports[game - 1];
  const expected = round ? proposedBans(round, report) : undefined;
  const approved = !!plan?.revision && !draft && plan?.source === data?.source;
  const sameEvent = !!eventID && session?.bound === eventID;
  const room = session?.room;
  const canWrite =
    !!room &&
    sameEvent &&
    !session?.status.inGame &&
    !clientsQuery.isError &&
    (index?.mode === "live" ||
      index?.mode === "lineup" ||
      (index?.mode === "test" &&
        room.players === 1 &&
        room.observers === 1 &&
        room.teams.every((t) => !t.players)));
  const closed = data?.status === "finished" || data?.status === "cancelled";
  const siteOnly = index?.mode === "lineup";
  const canApply = !siteOnly && canWrite && approved && !busy && !closed && !eventQuery.isError && !!map;
  const stateError = indexQuery.error || eventQuery.error || clientsQuery.error;
  const needSave = !!draft || !plan?.revision;
  const manualError = plan?.rounds?.map(manualIssue).findIndex(Boolean) ?? -1;
  const conflicts =
    plan && index
      ? index.maps.flatMap((m) => rosterIssues(plan.slots, m).map((text) => m.name + " · " + text))
      : [];
  const sourceChanged = !!plan && !!data && plan.source !== data.source;
  const dirtyVersion = draft && data && draft.revision !== data.plan.revision;
  const showIssue = sourceChanged
    ? "正选名单或选点结果有变动，请核对后同步。"
    : dirtyVersion
      ? "其他管理员已保存新版本，请刷新。"
      : conflicts[0] || (manualError >= 0 ? "第 " + (manualError + 1) + " 局需要填写人工调整原因。" : "");
  const reason = closed
    ? "赛事已结束或取消"
    : showIssue ||
      (!plan?.slots?.length
        ? "请先确认正选名单"
        : needSave
          ? "请先保存本场配置"
          : !session
            ? "等待客户端上线"
            : !sameEvent
              ? "请将大厅绑定到本场赛事"
              : !room
                ? "请读取当前大厅"
                : !canWrite
                  ? index?.mode === "test"
                    ? "测试仅允许一名管理员在观察者席"
                    : "暂时不可写入"
                  : !expected
                    ? "自动禁用待核对，可手动调整"
                    : "");
  const [versionEvent, setVersionEvent] = useState("");
  const composing = !!draft && eventID !== versionEvent;
  const observed = sameEvent ? room?.settings.playlistName : undefined;
  const maps = data && index ? siteMaps(data, index.maps) : [];
  const preferred = preview?.event === eventID && preview.observed === observed ? preview.playlist : observed;
  const current = maps.find((m) => m.playlist === preferred) ?? maps[0];
  const editorMap = siteOnly ? current : map;
  const siteReason =
    !data || !plan || !index || stateError
      ? "数据暂时不可用，请刷新。"
      : lineupProblem(data, plan, current, index.mode, !!draft, sameEvent ? room : undefined) ||
        (session?.status.inGame ? "正在比赛，返回大厅后再操作。" : !canWrite ? "请重新读取并核对大厅。" : "");
  const canLineup = !!current && !siteReason && canWrite && approved && !busy && !closed && !composing;

  useEffect(() => {
    if (!draft) return;
    const protect = (ev: BeforeUnloadEvent) => {
      ev.preventDefault();
      ev.returnValue = "";
    };
    window.addEventListener("beforeunload", protect);
    return () => window.removeEventListener("beforeunload", protect);
  }, [draft]);

  function edit(next: Plan) {
    if (busy) return;
    setVersionEvent(eventID);
    setDraft(next);
    setError("");
    setNotice("");
  }
  function clearDraft() {
    setDraft(undefined);
    setError("");
    setNotice("");
    setPinned(0);
    setPreview(undefined);
  }
  function choose(id: string) {
    if (draft && !window.confirm("切换赛事会放弃本页未保存的修改，继续吗？")) return;
    clearDraft();
    setSelected(id);
    setParams({ event: id }, { replace: true });
  }
  async function refresh() {
    if (draft && !window.confirm("刷新将放弃未保存的修改，继续吗？")) return;
    clearDraft();
    await Promise.all([indexQuery.refetch(), eventID && eventQuery.refetch(), clientsQuery.refetch()]);
  }
  async function readPicks() {
    if (draft || busy || !data) return;
    setWorking("readPicks");
    setError("");
    setNotice("");
    try {
      const latest = await eventQuery.refetch({ throwOnError: true });
      return latest.data;
    } catch (e) {
      setError(msg(e));
    } finally {
      setWorking("");
    }
  }
  async function save(verified?: Plan) {
    const candidate = verified ?? plan;
    if (!candidate || !data || busy || (!verified && showIssue) || composing) return;
    if (verified && (draft || verified.revision !== data.plan.revision || verified.source !== data.source)) {
      setError("选点或配置已更新，请重新核对。");
      return;
    }
    setWorking("save");
    setError("");
    setNotice("");
    try {
      const result = await api.put<{ revision: number }>(base + "/events/" + data.id, normalizePlan(candidate));
      const latest = await eventQuery.refetch({ throwOnError: true });
      setDraft(undefined);
      setNotice("已保存第 " + result.revision + " 版，未向游戏写入。");
      if (latest.data?.plan.revision !== result.revision) setError("已有更新的版本，请核对当前配置。");
    } catch (e) {
      setError(msg(e));
    } finally {
      setWorking("");
    }
  }
  async function act(action: RoomAction, scope: Scope = "all") {
    const lineup = scope === "lineup";
    if (!client || !session || working || (action === "apply" && (composing || !(lineup ? canLineup : canApply))))
      return;
    if (action === "apply" && (scope === "all" || scope === "bans") && !expected) return;
    if (
      action === "apply" &&
      !lineup &&
      data &&
      game !== data.next &&
      !window.confirm("当前选择第 " + game + " 局，站内下一局为第 " + data.next + " 局。仍要推送当前选择吗？")
    )
      return;
    const warning = action === "apply" && lineup && plan && current ? staleWarning(plan, current, room) : "";
    if (warning && !window.confirm(warning + "\n确认使用本图站内选点覆盖这些旧编号，并推送队名吗？")) return;
    setWorking(action);
    setError("");
    setNotice("");
    try {
      await api.post<RoomSession>(base + "/clients/" + client.id + "/room", {
        action,
        scope,
        ticket: session.ticket,
        event: eventID,
        game: lineup ? 0 : game,
        source: lineup ? data?.source : undefined,
        playlist: lineup ? current?.playlist : undefined,
        replaceStale: warning ? true : undefined,
        revision: plan?.revision ?? 0,
        expectedBans: lineup ? [] : (expected ?? []),
        jobId: session.job?.id || "",
        announcement: action === "announce" ? session.announcement || "" : "",
      });
    } catch (e) {
      setError(msg(e));
    } finally {
      await clientsQuery.refetch();
      setWorking("");
    }
  }
  function review() {
    if (!data || !plan) return;
    const diff = rosterChanges(plan, data.suggested);
    const lines = [
      "保留仍在正选名单中的队位和手动选点。新站内落点请在对应地图中单独同步。",
      diff.removed.length ? "移出 " + diff.removed.map((s) => s.name).join("、") : "",
      diff.newSlots.length ? "加入 " + diff.newSlots.map((s) => s.name).join("、") : "",
      "重新核对后仍需保存，确认更新草稿？",
    ].filter(Boolean);
    if (window.confirm(lines.join("\n"))) edit({ ...plan, slots: data.suggested, source: data.source });
  }

  if (!index)
    return (
      <div role="status" className="p-5 text-sm">
        {indexQuery.error ? msg(indexQuery.error) : "正在读取房间设置…"}
      </div>
    );
  if (composing)
    return (
      <div className="la-panel">
        当前赛事已变化，原草稿尚未提交。<Button onClick={() => choose(eventID)}>重新加载</Button>
      </div>
    );
  const assigned = map && plan ? plan.slots.filter((s) => currentSpot(s, map)).length : 0;
  const status = clientsQuery.isError
    ? "连接异常"
    : !session
      ? "未连接"
      : !session.status.format
        ? "等待游戏数据"
        : session.status.inGame
          ? "对局中"
          : sameEvent
            ? "已绑定"
            : "在线";

  return (
    <div className="liveapi-page">
      <PageHeader
        eyebrow="比赛控制"
        title="Apex 房间"
        actions={
          <div className="la-actions">
            <span className="la-mode">{modes[index.mode]}</span>
            <span className="la-dot" data-online={!!session && !clientsQuery.isError}>
              {status}
            </span>
            <Button size="sm" variant="secondary" disabled={busy || eventQuery.isFetching} onClick={refresh}>
              <RefreshCw size={15} />
              刷新
            </Button>
          </div>
        }
      />
      <ConnectionSettings modeLabel={modes[index.mode] ?? index.mode} />
      <div className="la-event">
        <label>
          当前赛事
          <select
            className="la-select"
            value={eventID}
            disabled={busy || !events.length}
            onChange={(e) => choose(e.target.value)}
          >
            {!events.length && <option>暂无赛事</option>}
            {events.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
              </option>
            ))}
          </select>
        </label>
        {data && plan && (
          <div className="la-actions">
            <span className="la-subtle">
              {data.roster.length} 支正选 · {needSave ? "待保存" : "版本 " + plan.revision}
            </span>
            {(!siteOnly || draft) && (
              <Button
                size="sm"
                variant={needSave ? "primary" : "secondary"}
                onClick={() => save()}
                disabled={!needSave || busy || !!showIssue}
              >
                <Save size={15} />
                {working === "save" ? "正在保存" : "保存配置"}
              </Button>
            )}
          </div>
        )}
      </div>
      <div className="la-panel la-system">
        <ClientPanel
          index={index}
          clients={clients}
          client={client}
          select={setClientID}
          event={eventID}
          refresh={clientsQuery.refetch}
          busy={!!working || !!session?.busy}
          act={act}
        />
        <RoomStatus session={session} index={index} writable={canWrite} disabled={!!working} act={act} />
      </div>
      {(error || stateError || showIssue || notice) && (
        <div
          className="la-feedback"
          data-alert={!!(error || stateError || showIssue)}
          role={error || stateError ? "alert" : "status"}
        >
          {error || stateError || showIssue ? <AlertTriangle size={16} /> : <CheckCircle2 size={16} />}
          <span>{error || (stateError ? msg(stateError) : showIssue || notice)}</span>
          {sourceChanged && !siteOnly && (
            <Button variant="secondary" size="sm" onClick={review} disabled={busy || !!draft}>
              核对名单
            </Button>
          )}
        </div>
      )}
      {data && plan && round && (
        <>
          {(siteOnly || data.landing?.mode === "draft") && (
            <SiteLineup
              key={data.id}
              data={data}
              plan={plan}
              index={index}
              maps={maps}
              active={current}
              room={sameEvent ? room : undefined}
              busy={busy}
              dirty={!!draft}
              reason={siteReason}
              setMap={(m) => setPreview({ event: data.id, observed, playlist: m.playlist })}
              load={readPicks}
              accept={(p, adjust) => {
                if (adjust) edit(p);
                else void save(p);
              }}
              push={() => act("apply", "lineup")}
            />
          )}
          {!siteOnly && (
            <>
              <SchedulePanel
                data={data}
                rounds={plan.rounds}
                maps={index.maps}
                game={game}
                disabled={busy}
                select={setPinned}
                change={(rounds, n) => {
                  edit({ ...plan, rounds });
                  setPinned(n);
                }}
              />
              <section className="la-apply" aria-label="应用到游戏">
                <div>
                  <strong>
                    第 {game} 局 · {map?.name || "未知地图"}
                  </strong>
                  <span>
                    {plan.slots.length} 队 · {assigned} 个落点 ·{" "}
                    {expected
                      ? expected.length
                        ? "禁用 " + expected.map((k) => mapLegend(index, k)).join("、")
                        : "无禁用"
                      : "禁用待核对"}
                  </span>
                  {reason && <small>{reason}</small>}
                </div>
                <div className="la-actions">
                  {data.next !== game && data.next <= plan.rounds.length && (
                    <Button variant="ghost" size="sm" disabled={busy} onClick={() => setPinned(data.next)}>
                      回到第 {data.next} 局
                    </Button>
                  )}
                  <details className="la-scopes">
                    <summary>
                      分项推送
                      <ChevronDown size={14} />
                    </summary>
                    <div onClick={(e) => e.currentTarget.closest("details")?.removeAttribute("open")}>
                      <Button
                        variant="ghost"
                        disabled={!canApply || !plan.slots.length}
                        onClick={() => act("apply", "names")}
                      >
                        只推队名
                      </Button>
                      <Button
                        variant="ghost"
                        disabled={!canApply || !plan.slots.length}
                        onClick={() => act("apply", "drops")}
                      >
                        地图与落点
                      </Button>
                      <Button
                        variant="ghost"
                        disabled={!canApply || !expected}
                        onClick={() => act("apply", "bans")}
                      >
                        只推禁用
                      </Button>
                    </div>
                  </details>
                  <Button disabled={!canApply || !!reason || !expected} onClick={() => act("apply")}>
                    <Play size={15} />
                    {session?.busy || working === "apply" ? "处理中…" : "应用本局配置"}
                  </Button>
                </div>
              </section>
              <BanPanel
                key={data.id + "-" + game}
                legends={index.legends}
                round={round}
                report={report}
                game={game}
                disabled={busy}
                onChange={(r) =>
                  edit({ ...plan, rounds: plan.rounds.map((item, i) => (i === game - 1 ? r : item)) })
                }
              />
            </>
          )}
          {editorMap && (
            <RosterEditor
              key={data.id}
              map={editorMap}
              siteOnly={siteOnly}
              slots={plan.slots}
              roster={data.roster}
              disabled={busy || sourceChanged}
              onChange={(slots) => edit({ ...plan, slots })}
            />
          )}
          <p className="la-tip">
            {siteOnly
              ? "未关联队位保持原样，游戏返回落点编号，地名按参考图匹配。"
              : "应用完整配置时，未选点的队伍会取消旧落点，未分配的空位会清除旧队名。房间只返回落点编号，地名按参考图匹配。禁用公告需单独发送。"}
          </p>
        </>
      )}
      {!eventID && <p className="la-panel">请先在赛事管理中创建比赛。</p>}
      {eventID && !data && !eventQuery.error && <p role="status">正在读取参赛名单与选点…</p>}
    </div>
  );
}
