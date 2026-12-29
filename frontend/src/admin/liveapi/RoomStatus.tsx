import { useState } from "react";
import { CheckCircle2, ChevronRight, MessagesSquare, RotateCcw, ShieldAlert, Square } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import type { LiveIndex, RoomAction, RoomSession } from "./types";
import { mapLegend } from "./schedule";

type Props = {
  session?: RoomSession;
  index: LiveIndex;
  disabled: boolean;
  writable: boolean;
  act: (action: RoomAction) => void;
};

export function RoomStatus({ session, index, disabled, writable, act }: Props) {
  const [open, setOpen] = useState(false);
  if (!session) return null;
  const { job, room, announcement } = session;
  const map = index.maps.find((m) => m.playlist === room?.settings.playlistName);
  const banned = room?.legends?.filter((l) => l.banned).map((l) => mapLegend(index, l.reference, l.name));
  const running = job?.state === "running";
  const available = !disabled && writable && !session.busy && !!room;
  return (
    <section className="la-status" aria-label="大厅读回">
      {job && (
        <div className="la-progress" data-state={job.state}>
          <div role="status" aria-live="polite">
            {job.state === "done" ? (
              <CheckCircle2 size={17} />
            ) : job.state === "failed" ? (
              <ShieldAlert size={17} />
            ) : null}
            <span>
              {job.game > 0 ? "第 " + job.game + " 局 · " : ""}
              {job.message}
              {!running && !!job.durationMs && ` · ${(job.durationMs / 1000).toFixed(1)} 秒`}
            </span>
            {job.total > 0 && (
              <span className="la-number">
                {job.done} / {job.total}
              </span>
            )}
            {running && (
              <Button size="sm" variant="danger" disabled={disabled} onClick={() => act("stop")}>
                <Square size={13} />
                停止
              </Button>
            )}
          </div>
          {running && (
            <progress max={job.total || 1} value={job.total ? job.done : undefined} aria-label="已处理指令" />
          )}
          {running && <small>停止只会取消后续写入。若连接断开，请重新绑定并读取大厅。</small>}
        </div>
      )}
      {room && (
        <>
          <div className="la-result">
            <div>
              <span className="la-label">
                游戏读回 · {new Date(session.readAt).toLocaleTimeString("zh-CN", { hour12: false })}
              </span>
              <strong>
                {map?.name || room.settings.playlistName} · {room.players} 人 · 已设{" "}
                {room.teams.filter((t) => t.spawnPoint > 0).length} 个落点
              </strong>
              <span>已禁用{banned?.length ? " " + banned.join("、") : " 0 名英雄"}</span>
            </div>
            <div className="la-actions">
              <Button size="sm" variant="ghost" onClick={() => setOpen(true)}>
                查看 20 队<ChevronRight size={14} />
              </Button>
              {session.undo && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={!available}
                  onClick={() => {
                    if (window.confirm("确认将房间还原到上一次写入之前？已发送的聊天消息不会撤回。"))
                      act("restore");
                  }}
                >
                  <RotateCcw size={14} />
                  还原
                </Button>
              )}
              {index.mode !== "lineup" && (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!available || !announcement}
                  onClick={() => {
                    if (window.confirm("将在当前大厅发送以下消息，发送后无法撤回。\n\n" + announcement))
                      act("announce");
                  }}
                >
                  <MessagesSquare size={15} />
                  公告禁用
                </Button>
              )}
            </div>
          </div>
          <Dialog
            open={open}
            onOpenChange={setOpen}
            title="大厅读回明细"
            description="显示上一次成功读取的游戏数据，落点地名按参考编号匹配。"
          >
            <table className="la-read-table">
              <thead>
                <tr>
                  <th>队号</th>
                  <th>队名</th>
                  <th>人数</th>
                  <th>落点</th>
                </tr>
              </thead>
              <tbody>
                {room.teams.map((t) => {
                  const spot = map?.spots?.find((s) => s.number === t.spawnPoint);
                  return (
                    <tr key={t.id}>
                      <td>{t.id - 1}</td>
                      <td>{t.name || "默认"}</td>
                      <td>{t.players}</td>
                      <td>
                        {t.spawnPoint > 0
                          ? t.spawnPoint + " · " + (spot?.name || "待核对")
                          : t.spawnPoint === 0
                            ? "默认"
                            : "已取消"}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </Dialog>
        </>
      )}
    </section>
  );
}
