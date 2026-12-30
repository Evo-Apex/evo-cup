import { useEffect, useState } from "react";

/**
 * BrandCarousel 品牌轮播（波 P137）：封面 + 附加图每 6 秒自动轮换。
 * 单图或空集不转、不画点。className 落在 img 上——BrandPage 的 .brand-cover
 * 与 Showcase 的 stage-background 都按元素类名给样式，类型不变。
 */
export function BrandCarousel({
  cover,
  gallery,
  className,
  alt = "",
  dots = false,
}: {
  cover?: string;
  gallery?: string[];
  className?: string;
  alt?: string;
  dots?: boolean;
}) {
  const frames = [cover, ...(gallery ?? [])].filter((u): u is string => Boolean(u && u.trim()));
  const [frame, setFrame] = useState(0);
  useEffect(() => {
    if (frames.length <= 1) return;
    const id = window.setInterval(() => {
      if (!document.hidden) setFrame((f) => (f + 1) % frames.length);
    }, 6000);
    return () => window.clearInterval(id);
  }, [frames.length]);
  if (frames.length === 0) return null;
  const current = frames[frame % frames.length];
  return (
    <>
      <img key={current} className={className} src={current} alt={alt} referrerPolicy="no-referrer" />
      {dots && frames.length > 1 ? (
        <span className="brand-dots" aria-hidden>
          {frames.map((u, i) => (
            <span key={u} className={i === frame % frames.length ? "brand-dot on" : "brand-dot"} />
          ))}
        </span>
      ) : null}
    </>
  );
}