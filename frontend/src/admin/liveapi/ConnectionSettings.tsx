import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, PlugZap } from "lucide-react";
import { Button } from "@/components/ui/button";
import { api, ApiError } from "@/lib/api";
import type { LiveSettings } from "./types";

const base = "/admin/liveapi";
const MODES = [
  { value: "off", label: "未启用" },
  { value: "read", label: "只读" },
  { value: "lineup", label: "仅队名与落点" },
  { value: "test", label: "单人测试" },
  { value: "live", label: "正式控房" },
] as const;
const msg = (e: unknown) => (e instanceof Error ? e.message : "保存失败，请重试。");

// 连接设置卡：env 是启动基线，这里存 DB 热生效（波 P126.9）。
// 改 origin/mode 不用重建容器；游戏侧启动项里的 WSS 地址变了才要重连。
export function ConnectionSettings({ modeLabel }: { modeLabel: string }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState<string>("off");
  const [origin, setOrigin] = useState("");
  const [psk, setPsk] = useState("");
  const [fast, setFast] = useState(true);
  const [touchedPsk, setTouchedPsk] = useState(false);
  const [saved, setSaved] = useState(false);
  const q = useQuery({
    queryKey: ["admin", "liveapi", "settings"],
    queryFn: () => api.get<LiveSettings>(base + "/settings"),
    enabled: open,
    retry: false,
  });
  const data = q.data;

  useEffect(() => {
    if (!data) return;
    setMode(data.mode);
    setOrigin(data.origin);
    setPsk(data.psk);
    setFast(data.fast);
    setTouchedPsk(false);
    setSaved(false);
  }, [data]);

  const mut = useMutation({
    mutationFn: () =>
      api.put<LiveSettings>(base + "/settings", {
        mode,
        origin: origin.trim(),
        psk: touchedPsk ? psk : undefined,
        fast,
      }),
    onSuccess: () => {
      setSaved(true);
      void qc.invalidateQueries({ queryKey: ["admin", "liveapi"] });
    },
  });

  const dirty =
    !!data &&
    (mode !== data.mode || origin.trim() !== data.origin || fast !== data.fast || (touchedPsk && psk !== data.psk));

  return (
    <div className="la-settings">
      <button type="button" className="la-settings-bar" onClick={() => setOpen((v) => !v)} aria-expanded={open}>
        <PlugZap size={15} />
        <span>连接设置</span>
        <span className="la-subtle">
          当前：{modeLabel}
          {data?.source === "db" ? " · 已存库" : " · env 基线"}
        </span>
        <ChevronDown size={15} className={open ? "la-settings-arrow" : undefined} data-open={open} />
      </button>
      {open && (
        <div className="la-settings-body">
          {q.isError && <p className="la-settings-note">{msg(q.error)}</p>}
          {data && (
            <>
              <div className="la-settings-grid">
                <label>
                  模式
                  <select className="la-select" value={mode} onChange={(e) => setMode(e.target.value)}>
                    {MODES.map((m) => (
                      <option key={m.value} value={m.value}>
                        {m.label}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  游戏侧 WSS 入口
                  <input
                    className="la-input"
                    value={origin}
                    placeholder="wss://evo.apexcup.xyz"
                    onChange={(e) => setOrigin(e.target.value)}
                  />
                </label>
                <label>
                  PSK（可选，留空=不改）
                  <input
                    className="la-input"
                    type="password"
                    value={psk}
                    placeholder={data.psk ? "已设置 ···" : "未设置"}
                    onChange={(e) => {
                      setTouchedPsk(true);
                      setPsk(e.target.value);
                    }}
                  />
                </label>
                <label className="la-settings-check">
                  <input type="checkbox" checked={fast} onChange={(e) => setFast(e.target.checked)} />
                  快速管线（25ms 批推）
                </label>
              </div>
              <div className="la-settings-foot">
                <span className="la-subtle">
                  env 基线：{data.env.mode}
                  {data.env.origin ? " · " + data.env.origin : " · 无入口"}
                  {data.updatedAt ? " · 存库于 " + new Date(data.updatedAt).toLocaleString() : ""}
                </span>
                <span className="la-settings-actions">
                  {saved && !dirty && <span className="la-subtle">已保存</span>}
                  <Button
                    size="sm"
                    variant={dirty ? "primary" : "secondary"}
                    disabled={!dirty || mut.isPending}
                    onClick={() => mut.mutate()}
                  >
                    {mut.isPending ? "保存中" : "保存设置"}
                  </Button>
                </span>
              </div>
              {mut.isError && <p className="la-settings-note" role="alert">{msg(mut.error)}</p>}
              {mut.error instanceof ApiError && mut.error.status === 400 && (
                <p className="la-settings-note">入口只认 wss://域名[:443]，或本机联调的 ws://127.0.0.1:端口；非 off 模式必填。</p>
              )}
            </>
          )}
          {!data && !q.isError && <p className="la-settings-note">读取设置…</p>}
        </div>
      )}
    </div>
  );
}
