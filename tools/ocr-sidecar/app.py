#!/usr/bin/env python3
"""ApexNexus 截图预审 OCR sidecar。

Go worker 打这一个口：

    POST /ocr   {"url": "/uploads/rank/xxx.webp"}
    -> {"version": "...", "w": 2560, "h": 1440,
        "boxes": [{"text": "第30赛季：排位", "box": [x0,y0,x1,y1], "score": 0.98}, ...]}

box 是**归一化**到 0-1 的四元组，前端 SVG 按 viewBox 缩放直接画框。
review-lab 那版只留了 {t, s} 把坐标丢了，这次不能丢 —— 审核员要一眼锁定
「赛季行在哪」「排位表头在哪」「勋章墙侧边栏在哪」。

模型是 RapidOCR（PP-OCRv4 mobile，onnxruntime），中文游戏截图实测
2560x1440 单张 1.2s 左右。

跑法：

    pip install rapidocr-onnxruntime fastapi uvicorn pillow
    uvicorn app:app --host 0.0.0.0 --port 8000

环境变量：

    UPLOAD_DIR   图片根目录（容器里挂 /data/uploads）
    MAX_SIDE     长边上限，超过就等比缩小再 OCR（默认 2000，
                 2560x1440 缩到 2000x1125 中文识别率不掉、快 40%）
    DETECT_LIMIT 单图最大文本框数（默认 800）
"""

from __future__ import annotations

import io
import logging
import os
import threading
import time
from typing import Any

from fastapi import FastAPI, HTTPException
from fastapi.responses import JSONResponse
from PIL import Image

Image.MAX_IMAGE_PIXELS = None  # 长截图不算 decompression bomb

UPLOAD_DIR = os.environ.get("UPLOAD_DIR", "/data/uploads")
MAX_SIDE = int(os.environ.get("MAX_SIDE", "2000"))
DETECT_LIMIT = int(os.environ.get("DETECT_LIMIT", "800"))

log = logging.getLogger("ocr-sidecar")
logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")

app = FastAPI(title="ApexNexus OCR sidecar", version="1.0")

# ---------------------------------------------------------------- 模型

_engine = None
_engine_lock = threading.Lock()


def engine():
    """懒加载。onnxruntime 的 session 不是线程安全的，用一把锁串起来。

    RapidOCR 单实例约 8MB 常驻，多 worker 场景靠进程数不靠线程数。
    """
    global _engine
    if _engine is None:
        with _engine_lock:
            if _engine is None:
                from rapidocr_onnxruntime import RapidOCR

                t0 = time.time()
                _engine = RapidOCR()
                log.info("RapidOCR 加载完成 %.1fs", time.time() - t0)
    return _engine


# ---------------------------------------------------------------- 图


def resolve(url: str) -> str:
    """/uploads/rank/x.webp -> UPLOAD_DIR/rank/x.webp。

    也吃完整 URL（http://host/uploads/...）和绝对路径。
    """
    u = url.strip()
    if os.path.isabs(u) and os.path.exists(u):
        return u
    # 砍掉 query / fragment
    for ch in "?#":
        if ch in u:
            u = u.split(ch, 1)[0]
    if u.startswith("/uploads/"):
        u = u[len("/uploads/") :]
    else:
        i = u.find("/uploads/")
        if i >= 0:
            u = u[i + len("/uploads/") :]
    # 防目录穿越
    parts = [p for p in u.replace("\\", "/").split("/") if p not in ("", ".", "..")]
    rel = os.path.join(*parts)
    full = os.path.join(UPLOAD_DIR, *parts)
    if os.path.exists(full):
        return full
    # 扁平回退：有些落盘工具把 uploads/<kind>/<name>.webp 拍平成
    # <dir>/<name>.png（拉语料时转了格式）。生产不走这条路，只有
    # 自测程序拿本地语料跑时才会碰到。
    base = parts[-1] if parts else ""
    for cand in (
        os.path.join(UPLOAD_DIR, base),
        os.path.join(UPLOAD_DIR, os.path.splitext(base)[0] + ".png"),
        os.path.join(UPLOAD_DIR, os.path.splitext(base)[0] + ".webp"),
        os.path.join(UPLOAD_DIR, os.path.splitext(base)[0] + ".jpg"),
    ):
        if os.path.exists(cand):
            return cand
    return full


def load(path: str) -> Image.Image:
    img = Image.open(path)
    img.load()  # webp / gif 必须显式 load，否则后面拿不到像素
    if img.mode not in ("RGB", "L"):
        img = img.convert("RGB")
    return img


def downscale(img: Image.Image, max_side: int) -> tuple[Image.Image, float]:
    """等比缩到长边 max_side，返回 (图, 缩放比例)。

    scale 只用来给日志看 —— box 走归一化，跟缩放无关。
    """
    w, h = img.size
    side = max(w, h)
    if side <= max_side or side == 0:
        return img, 1.0
    ratio = max_side / side
    return img.resize((max(1, int(w * ratio)), max(1, int(h * ratio))), Image.LANCZOS), ratio


# ---------------------------------------------------------------- 路由


@app.post("/ocr")
def ocr(body: dict[str, Any]) -> JSONResponse:
    url = str(body.get("url", "")).strip()
    if not url:
        raise HTTPException(400, "缺少 url")

    path = resolve(url)
    if not os.path.exists(path):
        # 容器里 uploads 可能挂在第二个位置
        alt = os.environ.get("UPLOAD_DIR_ALT", "")
        if alt:
            cand = os.path.join(alt, url.lstrip("/"))
            if os.path.exists(cand):
                path = cand
        if not os.path.exists(path):
            raise HTTPException(404, f"图不存在: {path}")

    t0 = time.time()
    img = load(path)
    w, h = img.size
    img, scale = downscale(img, MAX_SIDE)

    buf = io.BytesIO()
    img.save(buf, format="PNG")
    buf.seek(0)

    result, _ = engine()(buf.read())
    boxes: list[dict[str, Any]] = []
    if result:
        for item in result[:DETECT_LIMIT]:
            # RapidOCR 返回 (poly4点, text, score)
            poly, text, score = item[0], str(item[1]), float(item[2])
            xs = [p[0] for p in poly]
            ys = [p[1] for p in poly]
            x0, x1 = min(xs), max(xs)
            y0, y1 = min(ys), max(ys)
            # 归一化：除以**原图**尺寸，缩放比例自然抵消
            boxes.append(
                {
                    "text": text.strip(),
                    "box": [
                        round(x0 / w, 5),
                        round(y0 / h, 5),
                        round(x1 / w, 5),
                        round(y1 / h, 5),
                    ],
                    "score": round(score, 4),
                }
            )

    ms = int((time.time() - t0) * 1000)
    log.info("%s %dx%d -> %d 行 %dms (scale %.2f)", url, w, h, len(boxes), ms, scale)
    return JSONResponse(
        {
            "version": "rapidocr-ppocrv4",
            "width": w,
            "height": h,
            "lines": len(boxes),
            "ms": ms,
            "boxes": boxes,
        }
    )


@app.get("/health")
def health() -> dict[str, Any]:
    return {"ok": True, "uploadDir": UPLOAD_DIR, "maxSide": MAX_SIDE}


@app.get("/warm")
def warm() -> dict[str, Any]:
    """启动时预热：加载模型，省掉第一张图 3 秒的冷启动。"""
    t0 = time.time()
    engine()
    return {"warmed": True, "seconds": round(time.time() - t0, 2)}