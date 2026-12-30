import { useEffect, useRef } from "react";

import { useNewYear } from "@/lib/festival";

/**
 * 新年烟花画布（波 P132）：canvas rAF 粒子层。
 *
 * 三层东西：
 *  - 烟花：每 1.2~3s 在上方 12%~62% 高度随机炸一朵，26~48 颗粒子，
 *    重力 + 空气阻力 + 亮度衰减，`lighter` 合成出辉光；
 *  - 金尘：28 粒缓慢上飘的暖金微粒，正弦横漂，给静态烟花之间垫底；
 *  - 闸：useNewYear()（evo + 总闸）+ prefers-reduced-motion（直接不渲染）
 *    + visibilitychange（切后台停 rAF，回来续帧）。
 *
 * 父容器负责定位（absolute inset-0）与尺寸；画布自身 pointer-events:none。
 * 只进首屏平面一与开场幕布两处，不进全站，省得每页都烧 GPU。
 */

/** 烟花配色：金为主，红橙做变奏，全部暖色——压得住 EVO 蓝。 */
const BURST_COLORS = [
  "#f2d398",
  "#e6b45a",
  "#ffd27a",
  "#ff8a5c",
  "#ff6b52",
  "#fff3d6",
];

interface Spark {
  x: number;
  y: number;
  vx: number;
  vy: number;
  life: number;
  ttl: number;
  color: string;
  size: number;
}

interface Mote {
  /** 0~1 归一化坐标，resize 不追打。 */
  x: number;
  y: number;
  vy: number;
  phase: number;
  speed: number;
  size: number;
}

export function FireworksCanvas({ className, sparse }: { className?: string; sparse?: boolean }) {
  const festival = useNewYear();
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    if (!festival) return;
    const canvas = canvasRef.current;
    if (!canvas) return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    let width = 0;
    let height = 0;
    const resize = () => {
      const rect = canvas.getBoundingClientRect();
      width = rect.width;
      height = rect.height;
      canvas.width = Math.max(1, Math.round(width * dpr));
      canvas.height = Math.max(1, Math.round(height * dpr));
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    };
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(canvas);

    const sparks: Spark[] = [];
    const motes: Mote[] = [];
    for (let i = 0; i < 28; i += 1) {
      motes.push({
        x: Math.random(),
        y: Math.random(),
        vy: 0.012 + Math.random() * 0.02,
        phase: Math.random() * Math.PI * 2,
        speed: 0.6 + Math.random() * 1.4,
        size: 0.6 + Math.random() * 1.5,
      });
    }

    const burst = () => {
      const cx = (0.12 + Math.random() * 0.76) * width;
      const cy = (0.1 + Math.random() * 0.52) * height;
      const count = sparse ? 22 + Math.floor(Math.random() * 16) : 32 + Math.floor(Math.random() * 26);
      const primary = BURST_COLORS[Math.floor(Math.random() * BURST_COLORS.length)];
      const secondary = BURST_COLORS[Math.floor(Math.random() * BURST_COLORS.length)];
      const power = 1.8 + Math.random() * 1.9;
      for (let i = 0; i < count; i += 1) {
        const angle = (i / count) * Math.PI * 2 + Math.random() * 0.2;
        const speed = power * (0.55 + Math.random() * 0.75);
        sparks.push({
          x: cx,
          y: cy,
          vx: Math.cos(angle) * speed,
          vy: Math.sin(angle) * speed,
          life: 0,
          ttl: 1200 + Math.random() * 1000,
          color: Math.random() < 0.72 ? primary : secondary,
          size: 1.4 + Math.random() * 2.4,
        });
      }
    };

    let raf = 0;
    let last = performance.now();
    let nextBurst = last + 400;

    const tick = (now: number) => {
      const dt = Math.min(48, now - last);
      last = now;
      if (now >= nextBurst && sparks.length < 420) {
        burst();
        nextBurst = now + (sparse ? 2400 + Math.random() * 2600 : 1000 + Math.random() * 1500);
      }

      ctx.clearRect(0, 0, width, height);
      ctx.globalCompositeOperation = "lighter";

      // 金尘：慢上飘 + 正弦横漂，越过顶边回到底部。
      for (const mote of motes) {
        mote.y -= (mote.vy * dt) / 16.7 / 60;
        mote.phase += (dt / 1000) * mote.speed;
        if (mote.y < -0.04) {
          mote.y = 1.04;
          mote.x = Math.random();
        }
        const x = (mote.x + Math.sin(mote.phase) * 0.012) * width;
        const y = mote.y * height;
        ctx.globalAlpha = 0.22 + 0.18 * Math.sin(mote.phase * 2);
        ctx.fillStyle = "#f2d398";
        ctx.beginPath();
        ctx.arc(x, y, mote.size, 0, Math.PI * 2);
        ctx.fill();
      }

      // 烟花粒子：光晕垫底 + 实心核，重力 + 阻力 + 收缩淡出。
      for (let i = sparks.length - 1; i >= 0; i -= 1) {
        const spark = sparks[i];
        spark.life += dt;
        if (spark.life >= spark.ttl) {
          sparks.splice(i, 1);
          continue;
        }
        const step = dt / 16.7;
        spark.x += spark.vx * step;
        spark.y += spark.vy * step;
        spark.vy += 0.024 * step;
        const drag = Math.pow(0.988, step);
        spark.vx *= drag;
        spark.vy *= drag;
        const fade = 1 - spark.life / spark.ttl;
        // 光晕：三倍半径、低透明度，lighter 合成下叠出辉光。
        ctx.globalAlpha = fade * 0.3;
        ctx.fillStyle = spark.color;
        ctx.beginPath();
        ctx.arc(spark.x, spark.y, spark.size * 3, 0, Math.PI * 2);
        ctx.fill();
        ctx.globalAlpha = fade;
        ctx.beginPath();
        ctx.arc(spark.x, spark.y, spark.size * (0.45 + 0.55 * fade), 0, Math.PI * 2);
        ctx.fill();
      }

      ctx.globalAlpha = 1;
      ctx.globalCompositeOperation = "source-over";
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);

    // 切后台停帧，回前台续帧（last 重置防止大 dt 跳变）。
    const onVisibility = () => {
      cancelAnimationFrame(raf);
      if (!document.hidden) {
        last = performance.now();
        nextBurst = last + 600;
        raf = requestAnimationFrame(tick);
      }
    };
    document.addEventListener("visibilitychange", onVisibility);

    return () => {
      cancelAnimationFrame(raf);
      observer.disconnect();
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [festival, sparse]);

  if (!festival) return null;
  return <canvas ref={canvasRef} aria-hidden className={className} />;
}

export default FireworksCanvas;