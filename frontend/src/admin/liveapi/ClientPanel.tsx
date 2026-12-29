import { useState } from "react";
import { KeyRound, Monitor, Plus, RadioTower, RotateCcw, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { api } from "@/lib/api";
import { LaunchOptions } from "./LaunchOptions";
import type { ApexClient, Issued, LiveIndex, RoomAction } from "./types";

type ClientProps = {
  index: LiveIndex;
  clients: ApexClient[];
  client?: ApexClient;
  select: (id: string) => void;
  refresh: () => Promise<unknown>;
  busy: boolean;
  event: string;
  act: (action: RoomAction) => void;
};

function localTime(text: string) {
  return new Date(text).toLocaleString("zh-CN", {
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function ClientPanel({ index, clients, client, select, refresh, busy, event, act }: ClientProps) {
  const [open, setOpen] = useState(false);
  const [label, setLabel] = useState("");
  const [secret, setSecret] = useState<Issued>();
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [pending, setPending] = useState(false);
  const session = client?.session;
  const expired = !!client && new Date(client.expiresAt).getTime() <= Date.now();
  const boundName = index.events.find((t) => t.id === session?.bound)?.title;
  const boundHere = !!session?.bound && session.bound === event;
  const ready = !!session && !busy && !pending && !session.busy && session.status.format !== "Protobuf";
  const disabled = index.mode === "off";
  const reset = () => {
    setError("");
    setLabel("");
    setCopied(false);
    setSecret(undefined);
  };

  async function change(action: "new" | "rotate" | "revoke") {
    if (pending || disabled || (action !== "new" && !client)) return;
    if (action === "rotate" && !window.confirm("旧地址会立即失效，当前连接和房间绑定会断开。确认重新签发？"))
      return;
    if (action === "revoke" && !window.confirm("撤销后该客户端将断开，旧地址无法再次使用。确认撤销？")) return;
    setError("");
    setPending(true);
    try {
      const path = "/admin/liveapi/clients" + (action === "new" ? "" : "/" + client!.id + "/" + action);
      const next = await api.post<Issued>(path, action === "new" ? { label: label.trim() } : {});
      if (action === "revoke") {
        reset();
        select("");
      } else {
        setSecret(next);
        setCopied(false);
        select(next.id);
      }
      await refresh();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setPending(false);
    }
  }

  return (
    <section className="la-connection" aria-label="连接 Apex">
      <div className="la-device">
        <Monitor size={21} aria-hidden />
        <div>
          <div className="la-label">Apex 客户端</div>
          {clients.length ? (
            <select
              className="la-select"
              value={client?.id ?? ""}
              disabled={busy}
              aria-label="选择客户端"
              onChange={(e) => select(e.target.value)}
            >
              {clients.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.label} ·{" "}
                  {c.session
                    ? c.session.status.format
                      ? "在线"
                      : "已握手"
                    : new Date(c.expiresAt).getTime() <= Date.now()
                      ? "已过期"
                      : "离线"}
                </option>
              ))}
            </select>
          ) : (
            <strong>{disabled ? "入口未启用" : "还没有连接游戏"}</strong>
          )}
        </div>
      </div>
      <div className="la-connection-copy">
        {disabled
          ? "配置服务器入口后可连接游戏，赛程和队位仍可编辑。"
          : !client
            ? "创建专属地址，加入 Apex 启动项后重启游戏。"
            : expired
              ? "专属地址已过期，请重新签发。"
              : !session
                ? client.previous?.disconnected
                  ? client.previous.disconnected + "，等待 Apex 重连。"
                  : "等待 Apex 连接 · 有效期至 " + localTime(client.expiresAt)
                : !session.status.format
                  ? "已握手，等待 Apex 游戏数据。进入自定义房间后可读取大厅。"
                  : session.status.format === "Protobuf"
                    ? "请切换到 JSON 模式后重启游戏。"
                    : session.status.inGame
                      ? "对局中，已暂停写入。回到大厅后请重新读取。"
                      : session.bound
                        ? boundHere
                          ? "已绑定本场赛事"
                          : "已绑定 " + (boundName || "另一场赛事")
                        : "连接成功，请在自定义大厅内绑定赛事。"}
        {session && (
          <small>
            最后通信 {localTime(session.status.lastSeen)}{" "}
            {session.status.version && " · " + session.status.version}
            {session.status.format && " · " + session.status.format}
          </small>
        )}
        {!expired && !session && client?.previous && (
          <small>
            上次通信 {localTime(client.previous.lastSeen)} · 收到 {client.previous.frames ?? 0} 条游戏数据 ·
            指令回复 {client.previous.matched ?? 0}/{client.previous.sent ?? 0}
          </small>
        )}
      </div>
      <div className="la-actions">
        {session && (
          <>
            <Button size="sm" variant="secondary" disabled={!ready} onClick={() => act("read")}>
              读取大厅
            </Button>
            {session.bound ? (
              <Button
                size="sm"
                variant="outline"
                disabled={!ready}
                onClick={() => {
                  if (window.confirm("解除后将丢失此连接保存的还原点，游戏配置保持原样。继续吗？")) act("unbind");
                }}
              >
                解除绑定
              </Button>
            ) : (
              <Button
                size="sm"
                variant="ion"
                disabled={!ready || !event || session.status.inGame}
                onClick={() => act("bind")}
              >
                <RadioTower size={15} />
                绑定本场
              </Button>
            )}
          </>
        )}
        <Button
          size="sm"
          variant={!client ? "primary" : "secondary"}
          disabled={disabled || busy || !!session?.busy}
          onClick={() => {
            reset();
            setOpen(true);
          }}
        >
          {client ? <KeyRound size={15} /> : <Plus size={15} />}
          {client ? "管理地址" : "添加客户端"}
        </Button>
      </div>
      <Dialog
        open={open}
        title={secret ? "保存 Apex 启动项" : "Apex 客户端"}
        onOpenChange={(value) => {
          if (pending) return;
          if (!value && secret && !copied && !window.confirm("地址只显示一次。尚未复制，确认关闭？")) return;
          setOpen(value);
          if (!value) reset();
        }}
      >
        <div className="la-modal space-y-4">
          {secret ? (
            <>
              <p>专属地址有效期至 {localTime(secret.expiresAt)}，关闭后无法再查看。请勿截图或分享。</p>
              <LaunchOptions url={secret.url} onCopied={() => setCopied(true)} />
              <ol className="la-steps">
                <li>确认已粘贴到 Apex 启动项后再关闭。若 Windows 无法粘贴，请点「显示并全选」后手动复制。</li>
                <li>重启 Apex，创建自定义比赛，以管理员身份留在观察者席，再回此页绑定。</li>
              </ol>
              {index.psk && <p>此服务器启用了请求密钥，请向站点维护者核对所有接收端的配置。</p>}
            </>
          ) : (
            <>
              {client && (
                <div className="la-address">
                  <strong>{client.label}</strong>
                  <p>
                    {client.session ? "在线" : "离线"} · 有效期至 {localTime(client.expiresAt)}
                  </p>
                  <div className="la-actions">
                    <Button variant="secondary" size="sm" disabled={pending} onClick={() => change("rotate")}>
                      <RotateCcw size={15} />
                      重新签发
                    </Button>
                    <Button variant="danger" size="sm" disabled={pending} onClick={() => change("revoke")}>
                      <Trash2 size={15} />
                      撤销地址
                    </Button>
                  </div>
                </div>
              )}
              <form
                className="space-y-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  void change("new");
                }}
              >
                <label>
                  新客户端名称
                  <input
                    className="la-input"
                    required
                    autoComplete="off"
                    maxLength={36}
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                    placeholder="例如 主裁判电脑"
                  />
                </label>
                <p>一台电脑使用一个地址。只有你能管理自己签发的客户端。</p>
                <Button type="submit" disabled={pending || !label.trim()}>
                  <Plus size={16} />
                  生成专属地址
                </Button>
              </form>
            </>
          )}
          {error && (
            <p className="la-error" role="alert">
              {error}
            </p>
          )}
        </div>
      </Dialog>
    </section>
  );
}
