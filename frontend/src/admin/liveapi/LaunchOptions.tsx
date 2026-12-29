import { useEffect, useRef, useState } from "react";
import { Check, Copy, Eye, EyeOff } from "lucide-react";
import { Button } from "@/components/ui/button";

type Scope = "args" | "url";
type LaunchProps = { url: string; onCopied: () => void };

export function launchText(url: string, scope: Scope): string {
  if (scope === "url") return url;
  return `+cl_liveapi_enabled 1 +cl_liveapi_use_protobuf 0 +cl_liveapi_ws_servers "${url}"`;
}

export function LaunchLine({ url, scope, visible, onCopied }: LaunchProps & { scope: Scope; visible: boolean }) {
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (visible) {
      input.current?.focus({ preventScroll: true });
      input.current?.select();
    }
  }, [visible]);

  // 隐藏时卸载输入框，避免真实凭据留在 value、提示或辅助文本里。
  if (!visible) return <span className="la-secret-mask">内容已隐藏，可直接复制</span>;
  return (
    <input
      ref={input}
      type="text"
      dir="ltr"
      readOnly
      autoComplete="off"
      spellCheck={false}
      aria-label={scope === "args" ? "完整启动项" : "专属地址"}
      value={launchText(url, scope)}
      onFocus={(e) => e.currentTarget.select()}
      onClick={(e) => e.currentTarget.select()}
      onCopy={(e) => {
        const { selectionStart, selectionEnd, value } = e.currentTarget;
        if (selectionStart === 0 && selectionEnd === value.length) onCopied();
      }}
    />
  );
}

export function LaunchOptions({ url, onCopied }: LaunchProps) {
  const [scope, setScope] = useState<Scope>("args");
  const [visible, setVisible] = useState(false);
  const [status, setStatus] = useState<"idle" | "copying" | "copied" | "failed">("idle");
  const attempt = useRef(0);
  const full = scope === "args";
  const done = status === "copied";

  useEffect(
    () => () => {
      attempt.current++;
    },
    [],
  );

  function choose(next: Scope) {
    if (next === scope) return;
    attempt.current++;
    setScope(next);
    setVisible(false);
    setStatus("idle");
  }

  function copied() {
    setStatus("copied");
    onCopied();
  }

  async function copy() {
    const id = ++attempt.current;
    setStatus("copying");
    try {
      await navigator.clipboard.writeText(launchText(url, scope));
      if (id === attempt.current) copied();
    } catch {
      if (id === attempt.current) setStatus("failed");
    }
  }

  return (
    <div className="la-secret">
      <div className="la-secret-scope" role="group" aria-label="复制范围">
        <button type="button" aria-pressed={full} onClick={() => choose("args")}>
          完整启动项
        </button>
        <button type="button" aria-pressed={!full} onClick={() => choose("url")}>
          仅地址
        </button>
      </div>
      <p>
        {full ? (
          "只连接 Evo Cup 时，粘贴整行并保留其他启动参数。已有 Overstat 或导播台请选「仅地址」。"
        ) : (
          <>
            在原有 <code>+cl_liveapi_ws_servers</code>{" "}
            引号内追加地址，用英文逗号分隔，不加空格。保留其他地址并使用 JSON 格式，推送前暂停其他平台写入。
          </>
        )}
      </p>
      <LaunchLine url={url} scope={scope} visible={visible} onCopied={copied} />
      <div className="la-actions">
        <Button type="button" size="sm" onClick={copy} disabled={status === "copying"}>
          {done ? <Check size={15} aria-hidden /> : <Copy size={15} aria-hidden />}
          <span role="status">
            {status === "copying" ? "复制中…" : (done ? "已复制" : "复制") + (full ? "完整启动项" : "地址")}
          </span>
        </Button>
        <Button type="button" variant="secondary" size="sm" onClick={() => setVisible(!visible)}>
          {visible ? <EyeOff size={15} aria-hidden /> : <Eye size={15} aria-hidden />}
          {visible ? "隐藏" : "显示并全选"}
        </Button>
      </div>
      {status === "failed" && (
        <p className="la-error" role="alert">
          {visible
            ? "浏览器无法自动复制，请点击上方内容全选后手动复制。"
            : "浏览器无法自动复制，请点「显示并全选」后手动复制。"}
        </p>
      )}
    </div>
  );
}
