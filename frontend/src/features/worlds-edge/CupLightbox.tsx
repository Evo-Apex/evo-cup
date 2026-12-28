import { useCallback, useEffect, useState } from "react";

/**
 * 波 P126.5：页内图片查看器（示例图 / 审核页缩略图共用）。
 * 点开不跳新页——fixed 覆盖层 + Esc/点背景关闭。
 */

export function useCupLightbox() {
  const [src, setSrc] = useState<string | null>(null);
  const open = useCallback((s: string) => setSrc(s), []);
  const close = useCallback(() => setSrc(null), []);
  useEffect(() => {
    if (!src) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setSrc(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [src]);
  return { src, open, close };
}

export function CupLightbox({ src, onClose }: { src: string | null; onClose: () => void }) {
  if (!src) return null;
  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="图片查看"
      className="fixed inset-0 z-[90] flex items-center justify-center bg-[#050b16]/90 p-6 backdrop-blur-sm"
      onClick={onClose}
    >
      <button
        type="button"
        className="absolute right-5 top-4 rounded-full bg-white/15 px-3 py-1 text-sm font-bold text-white hover:bg-white/25"
        onClick={onClose}
      >
        ✕ 关闭
      </button>
      <img src={src} alt="查看" className="max-h-[88vh] max-w-[92vw] rounded-xl shadow-2xl" onClick={(e) => e.stopPropagation()} />
    </div>
  );
}