import { useEffect, useRef } from "react";

import { useNewYear } from "@/lib/festival";

/**
 * 新年烟花层（波 P132 canvas 2D → 波 P136 three.js）：
 *
 *  - 火箭从屏底升空、拖光迹爬到屏高 8%~52% 炸开——不是随机点爆，是
 *    「放一场烟花」的节奏；两成概率 2~3 发齐射；
 *  - 每朵 90~210 粒球形散开（z 向压扁出纵深），重力 + 阻力 + 闪烁衰减，
 *    LineSegments 拖尾（头亮尾黑，additive 下就是渐隐光迹）；
 *  - 辉光层：同一份几何挂第二个材质（点径 ×3.4、透明度 ×0.22），additive
 *    叠出伪 bloom——旧 canvas2D 版「三倍半径光晕垫底」的 three 版；
 *  - 26 粒金尘慢飘垫底；
 *  - 闸：useNewYear() + prefers-reduced-motion（不渲染）
 *    + visibilitychange（切后台停帧，回来续）。
 *  - three 走 import("three") 按需加载——vite 拆独立 chunk，节日层开着才拉。
 *
 * 父容器负责定位与尺寸；画布自身 pointer-events:none。
 * 挂载点三处：首屏 hero、全页层、开场幕布。
 */

/** 烟花配色：金为主，红橙做变奏，全部暖色——压得住 EVO 蓝。 */
const BURST_COLORS = [0xf2d398, 0xe6b45a, 0xffd27a, 0xff8a5c, 0xff6b52, 0xfff3d6];
const ROCKET_COLOR = 0xfff3d6;
const FLASH_COLOR = 0xfff8e8;
const DUST_COLOR = 0xf2d398;

/** 粒子池上限：4 发火箭在空 + 几朵余烬都用不满。 */
const MAX = 4200;
const DUST = 26;

const POINTS_VS = /* glsl */ `
attribute float psize;
attribute float palpha;
attribute vec3 pcolor;
uniform float uScale;
uniform float uPr;
uniform float uMul;
uniform float uA;
varying vec3 vColor;
varying float vAlpha;
void main() {
  vColor = pcolor;
  vAlpha = palpha;
  vec4 mv = modelViewMatrix * vec4(position, 1.0);
  // z=0 平面 1 世界单位 = 1 CSS px；uPr 把点径换算到 drawing buffer
  gl_PointSize = psize * uMul * uPr * (uScale / max(1.0, -mv.z));
  gl_Position = projectionMatrix * mv;
}
`;

const POINTS_FS = /* glsl */ `
uniform sampler2D uTex;
uniform float uA;
varying vec3 vColor;
varying float vAlpha;
void main() {
  float a = texture2D(uTex, gl_PointCoord).a * vAlpha * uA;
  if (a < 0.004) discard;
  gl_FragColor = vec4(vColor, a);
}
`;

interface Dust {
  x: number;
  y: number;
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

    let disposed = false;
    let teardown: (() => void) | null = null;

    void (async () => {
      const THREE = await import("three");
      if (disposed) return;

      let width = Math.max(1, canvas.getBoundingClientRect().width);
      let height = Math.max(1, canvas.getBoundingClientRect().height);
      const dpr = Math.min(window.devicePixelRatio || 1, 2);

      const renderer = new THREE.WebGLRenderer({
        canvas,
        alpha: true,
        antialias: true,
        // 验证脚本靠 toDataURL 数亮像素抓爆开帧
        preserveDrawingBuffer: true,
      });
      renderer.setPixelRatio(dpr);
      renderer.setSize(width, height, false);

      const scene = new THREE.Scene();
      const camera = new THREE.PerspectiveCamera(60, width / height, 1, 5000);
      const fitCamera = () => {
        camera.aspect = width / height;
        // 相机距离由 fov 与屏高定死：z=0 平面世界单位 = CSS px
        camera.position.z = height / 2 / Math.tan(((camera.fov / 2) * Math.PI) / 180);
        camera.updateProjectionMatrix();
      };
      fitCamera();

      // 辉光贴图：64px 径向渐变白心 → 透明边
      const texCanvas = document.createElement("canvas");
      texCanvas.width = texCanvas.height = 64;
      const tg = texCanvas.getContext("2d")!;
      const grad = tg.createRadialGradient(32, 32, 0, 32, 32, 32);
      grad.addColorStop(0, "rgba(255,255,255,1)");
      grad.addColorStop(0.22, "rgba(255,255,255,0.9)");
      grad.addColorStop(0.55, "rgba(255,255,255,0.25)");
      grad.addColorStop(1, "rgba(255,255,255,0)");
      tg.fillStyle = grad;
      tg.fillRect(0, 0, 64, 64);
      const glowTex = new THREE.CanvasTexture(texCanvas);

      const pointMat = new THREE.ShaderMaterial({
        uniforms: {
          uTex: { value: glowTex },
          uScale: { value: camera.position.z },
          uPr: { value: dpr },
          uMul: { value: 1 },
          uA: { value: 1 },
        },
        vertexShader: POINTS_VS,
        fragmentShader: POINTS_FS,
        transparent: true,
        depthWrite: false,
        blending: THREE.AdditiveBlending,
      });
      // 辉光层：同一份几何、第二个材质——点径 ×3.4、透明度 ×0.22，
      // additive 叠出伪 bloom。细火星在大暗屏上单看等于隐形，垫这层才「看得见」。
      const glowMat = new THREE.ShaderMaterial({
        uniforms: {
          uTex: { value: glowTex },
          uScale: { value: camera.position.z },
          uPr: { value: dpr },
          uMul: { value: 3.4 },
          uA: { value: 0.22 },
        },
        vertexShader: POINTS_VS,
        fragmentShader: POINTS_FS,
        transparent: true,
        depthWrite: false,
        blending: THREE.AdditiveBlending,
      });

      // ---- 粒子池：position/color/size/alpha 走 GPU，速度/寿命走 CPU ----
      const pos = new Float32Array(MAX * 3);
      const vel = new Float32Array(MAX * 3);
      const col = new Float32Array(MAX * 3);
      const siz = new Float32Array(MAX);
      const baseSiz = new Float32Array(MAX);
      const alp = new Float32Array(MAX);
      const life = new Float32Array(MAX);
      const ttl = new Float32Array(MAX);
      const seed = new Float32Array(MAX);
      const kind = new Uint8Array(MAX); // 0=火星 1=火箭
      let cursor = 0;
      let rocketsAlive = 0;

      const alloc = () => {
        for (let n = 0; n < MAX; n += 1) {
          cursor = (cursor + 1) % MAX;
          if (life[cursor] >= ttl[cursor]) return cursor;
        }
        return -1;
      };

      const pointsGeo = new THREE.BufferGeometry();
      const posAttr = new THREE.BufferAttribute(pos, 3).setUsage(THREE.DynamicDrawUsage);
      const colAttr = new THREE.BufferAttribute(col, 3).setUsage(THREE.DynamicDrawUsage);
      const sizAttr = new THREE.BufferAttribute(siz, 1).setUsage(THREE.DynamicDrawUsage);
      const alpAttr = new THREE.BufferAttribute(alp, 1).setUsage(THREE.DynamicDrawUsage);
      pointsGeo.setAttribute("position", posAttr);
      pointsGeo.setAttribute("pcolor", colAttr);
      pointsGeo.setAttribute("psize", sizAttr);
      pointsGeo.setAttribute("palpha", alpAttr);
      const points = new THREE.Points(pointsGeo, pointMat);
      points.frustumCulled = false;
      scene.add(points);
      const glowPoints = new THREE.Points(pointsGeo, glowMat);
      glowPoints.frustumCulled = false;
      scene.add(glowPoints);

      // ---- 拖尾：每粒一线段，A 头 B 尾；A 端染黑，additive 下即渐隐 ----
      const tpos = new Float32Array(MAX * 6);
      const tcol = new Float32Array(MAX * 6);
      const lineGeo = new THREE.BufferGeometry();
      const tposAttr = new THREE.BufferAttribute(tpos, 3).setUsage(THREE.DynamicDrawUsage);
      const tcolAttr = new THREE.BufferAttribute(tcol, 3).setUsage(THREE.DynamicDrawUsage);
      lineGeo.setAttribute("position", tposAttr);
      lineGeo.setAttribute("color", tcolAttr);
      const lineMat = new THREE.LineBasicMaterial({
        vertexColors: true,
        transparent: true,
        depthWrite: false,
        blending: THREE.AdditiveBlending,
      });
      const lines = new THREE.LineSegments(lineGeo, lineMat);
      lines.frustumCulled = false;
      scene.add(lines);

      // ---- 金尘：共享 pointMat 的第二套 Points ----
      const dust: Dust[] = [];
      const dPos = new Float32Array(DUST * 3);
      const dCol = new Float32Array(DUST * 3);
      const dSiz = new Float32Array(DUST);
      const dAlp = new Float32Array(DUST);
      const dc = new THREE.Color(DUST_COLOR);
      for (let i = 0; i < DUST; i += 1) {
        dust.push({
          x: (Math.random() - 0.5) * width,
          y: (Math.random() - 0.5) * height,
          phase: Math.random() * Math.PI * 2,
          speed: 0.6 + Math.random() * 1.4,
          size: 0.7 + Math.random() * 1.6,
        });
        dCol[i * 3] = dc.r;
        dCol[i * 3 + 1] = dc.g;
        dCol[i * 3 + 2] = dc.b;
        dSiz[i] = dust[i].size;
      }
      const dustGeo = new THREE.BufferGeometry();
      const dPosAttr = new THREE.BufferAttribute(dPos, 3).setUsage(THREE.DynamicDrawUsage);
      const dColAttr = new THREE.BufferAttribute(dCol, 3);
      const dSizAttr = new THREE.BufferAttribute(dSiz, 1);
      const dAlpAttr = new THREE.BufferAttribute(dAlp, 1).setUsage(THREE.DynamicDrawUsage);
      dustGeo.setAttribute("position", dPosAttr);
      dustGeo.setAttribute("pcolor", dColAttr);
      dustGeo.setAttribute("psize", dSizAttr);
      dustGeo.setAttribute("palpha", dAlpAttr);
      const dustPoints = new THREE.Points(dustGeo, pointMat);
      dustPoints.frustumCulled = false;
      scene.add(dustPoints);

      const tmpColor = new THREE.Color();

      const burst = (cx: number, cy: number, cz: number) => {
        const primary = BURST_COLORS[Math.floor(Math.random() * BURST_COLORS.length)];
        const secondary = BURST_COLORS[Math.floor(Math.random() * BURST_COLORS.length)];
        const power = 0.85 + Math.random() * 0.75;
        // 中心闪光：大粒径短命一粒，炸开瞬间的亮核
        const fi = alloc();
        if (fi >= 0) {
          const f3 = fi * 3;
          pos[f3] = cx;
          pos[f3 + 1] = cy;
          pos[f3 + 2] = cz;
          vel[f3] = vel[f3 + 1] = vel[f3 + 2] = 0;
          tmpColor.setHex(FLASH_COLOR);
          col[f3] = tmpColor.r;
          col[f3 + 1] = tmpColor.g;
          col[f3 + 2] = tmpColor.b;
          life[fi] = 0;
          ttl[fi] = 0.2;
          baseSiz[fi] = 40;
          siz[fi] = 40;
          alp[fi] = 1;
          seed[fi] = Math.random();
          kind[fi] = 0;
        }
        const count = (sparse ? 90 : 130) + Math.floor(Math.random() * (sparse ? 60 : 80));
        for (let n = 0; n < count; n += 1) {
          const i = alloc();
          if (i < 0) return;
          const i3 = i * 3;
          // 球面均匀方向，z 压扁 0.4 出纵深不糊屏
          const theta = Math.random() * Math.PI * 2;
          const phi = Math.acos(2 * Math.random() - 1);
          const speed = (60 + Math.random() * 125) * power;
          pos[i3] = cx;
          pos[i3 + 1] = cy;
          pos[i3 + 2] = cz;
          vel[i3] = Math.sin(phi) * Math.cos(theta) * speed;
          vel[i3 + 1] = Math.sin(phi) * Math.sin(theta) * speed;
          vel[i3 + 2] = Math.cos(phi) * speed * 0.4;
          tmpColor.setHex(Math.random() < 0.75 ? primary : secondary);
          if (Math.random() < 0.1) tmpColor.setHex(0xfff8e8);
          col[i3] = tmpColor.r;
          col[i3 + 1] = tmpColor.g;
          col[i3 + 2] = tmpColor.b;
          life[i] = 0;
          ttl[i] = 1.4 + Math.random() * 1.1;
          seed[i] = Math.random();
          baseSiz[i] = 2.4 + Math.random() * 3.4;
          siz[i] = baseSiz[i];
          alp[i] = 1;
          kind[i] = 0;
        }
      };

      const launchRocket = () => {
        const i = alloc();
        if (i < 0) return;
        const i3 = i * 3;
        const flight = 0.9 + Math.random() * 0.6;
        const x0 = (0.12 + Math.random() * 0.76) * width - width / 2;
        const y0 = -height / 2 - 8;
        const targetY = height / 2 - (0.08 + Math.random() * 0.44) * height;
        pos[i3] = x0;
        pos[i3 + 1] = y0;
        pos[i3 + 2] = (Math.random() - 0.5) * 60;
        vel[i3] = (Math.random() - 0.5) * 26;
        vel[i3 + 1] = (targetY - y0) / flight;
        vel[i3 + 2] = 0;
        tmpColor.setHex(ROCKET_COLOR);
        col[i3] = tmpColor.r;
        col[i3 + 1] = tmpColor.g;
        col[i3 + 2] = tmpColor.b;
        life[i] = 0;
        ttl[i] = flight;
        seed[i] = Math.random();
        baseSiz[i] = 4;
        siz[i] = 4;
        alp[i] = 0.95;
        kind[i] = 1;
        rocketsAlive += 1;
      };

      const resize = () => {
        const rect = canvas.getBoundingClientRect();
        width = Math.max(1, rect.width);
        height = Math.max(1, rect.height);
        renderer.setSize(width, height, false);
        fitCamera();
        pointMat.uniforms.uScale.value = camera.position.z;
        glowMat.uniforms.uScale.value = camera.position.z;
      };
      const observer = new ResizeObserver(resize);
      observer.observe(canvas);

      console.info(
        `[festival] fireworks=three.js r${THREE.REVISION} mode=${sparse ? "sparse" : "full"} pool=${MAX}`,
      );

      let raf = 0;
      let last = performance.now();
      let nextRocket = last + 260;
      const pendingLaunches: number[] = [];

      const tick = (now: number) => {
        const dt = Math.min(50, now - last) / 1000;
        last = now;

        while (pendingLaunches.length > 0 && pendingLaunches[0] <= now) {
          pendingLaunches.shift();
          launchRocket();
        }
        if (now >= nextRocket && rocketsAlive < 4) {
          launchRocket();
          if (Math.random() < 0.35) {
            pendingLaunches.push(now + 160 + Math.random() * 260);
            if (Math.random() < 0.5) pendingLaunches.push(now + 340 + Math.random() * 320);
          }
          nextRocket = now + (sparse ? 650 + Math.random() * 1300 : 550 + Math.random() * 900);
        }

        for (let i = 0; i < MAX; i += 1) {
          if (life[i] >= ttl[i]) continue;
          life[i] += dt;
          const i3 = i * 3;
          const i6 = i * 6;
          if (life[i] >= ttl[i]) {
            alp[i] = 0;
            tpos[i6] = tpos[i6 + 3] = pos[i3];
            tpos[i6 + 1] = tpos[i6 + 4] = pos[i3 + 1];
            tpos[i6 + 2] = tpos[i6 + 5] = pos[i3 + 2];
            tcol[i6] = tcol[i6 + 1] = tcol[i6 + 2] = 0;
            tcol[i6 + 3] = tcol[i6 + 4] = tcol[i6 + 5] = 0;
            if (kind[i] === 1) {
              rocketsAlive -= 1;
              burst(pos[i3], pos[i3 + 1], pos[i3 + 2]);
            }
            continue;
          }
          let fade: number;
          if (kind[i] === 1) {
            // 火箭：匀速爬升 + 轻微横摆，到点即炸
            pos[i3] += (vel[i3] + Math.sin(life[i] * 16 + seed[i] * 9) * 16) * dt;
            pos[i3 + 1] += vel[i3 + 1] * dt;
            alp[i] = 0.95;
            siz[i] = 4;
            fade = 1;
          } else {
            vel[i3 + 1] -= 42 * dt;
            const drag = Math.pow(0.985, dt * 60);
            vel[i3] *= drag;
            vel[i3 + 1] *= drag;
            vel[i3 + 2] *= drag;
            pos[i3] += vel[i3] * dt;
            pos[i3 + 1] += vel[i3 + 1] * dt;
            pos[i3 + 2] += vel[i3 + 2] * dt;
            const f = 1 - life[i] / ttl[i];
            const tw = 0.72 + 0.28 * Math.sin(life[i] * 34 + seed[i] * 40);
            alp[i] = Math.pow(f, 1.25) * tw;
            siz[i] = baseSiz[i] * (0.45 + 0.55 * f);
            fade = alp[i] * 0.75;
          }
          // 拖尾：A 端 = 位置回推 vel×trailK 染黑，B 端 = 当前位置染亮
          const tk = kind[i] === 1 ? 0.05 : 0.12;
          tpos[i6] = pos[i3] - vel[i3] * tk;
          tpos[i6 + 1] = pos[i3 + 1] - vel[i3 + 1] * tk;
          tpos[i6 + 2] = pos[i3 + 2] - vel[i3 + 2] * tk;
          tpos[i6 + 3] = pos[i3];
          tpos[i6 + 4] = pos[i3 + 1];
          tpos[i6 + 5] = pos[i3 + 2];
          tcol[i6] = tcol[i6 + 1] = tcol[i6 + 2] = 0;
          tcol[i6 + 3] = col[i3] * fade;
          tcol[i6 + 4] = col[i3 + 1] * fade;
          tcol[i6 + 5] = col[i3 + 2] * fade;
        }

        for (let d = 0; d < DUST; d += 1) {
          const m = dust[d];
          m.y += (9 + m.speed * 11) * dt;
          m.phase += dt * m.speed;
          if (m.y > height / 2 + 20) {
            m.y = -height / 2 - 20;
            m.x = (Math.random() - 0.5) * width;
          }
          const d3 = d * 3;
          dPos[d3] = m.x + Math.sin(m.phase) * 14;
          dPos[d3 + 1] = m.y;
          dPos[d3 + 2] = -40;
          dAlp[d] = 0.16 + 0.13 * Math.sin(m.phase * 2.3);
        }
        dPosAttr.needsUpdate = true;
        dAlpAttr.needsUpdate = true;

        posAttr.needsUpdate = true;
        colAttr.needsUpdate = true;
        sizAttr.needsUpdate = true;
        alpAttr.needsUpdate = true;
        tposAttr.needsUpdate = true;
        tcolAttr.needsUpdate = true;
        renderer.render(scene, camera);
        raf = requestAnimationFrame(tick);
      };
      raf = requestAnimationFrame(tick);

      const onVisibility = () => {
        cancelAnimationFrame(raf);
        if (!document.hidden) {
          last = performance.now();
          nextRocket = last + 400;
          raf = requestAnimationFrame(tick);
        }
      };
      document.addEventListener("visibilitychange", onVisibility);

      teardown = () => {
        cancelAnimationFrame(raf);
        observer.disconnect();
        document.removeEventListener("visibilitychange", onVisibility);
        pointsGeo.dispose();
        lineGeo.dispose();
        dustGeo.dispose();
        pointMat.dispose();
        glowMat.dispose();
        lineMat.dispose();
        glowTex.dispose();
        renderer.dispose();
      };
    })();

    return () => {
      disposed = true;
      if (teardown) teardown();
    };
  }, [festival, sparse]);

  if (!festival) return null;
  return <canvas ref={canvasRef} aria-hidden className={className} />;
}

export default FireworksCanvas;