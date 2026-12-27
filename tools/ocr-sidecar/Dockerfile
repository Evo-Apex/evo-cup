# ApexNexus OCR sidecar
#
# Go worker 打 POST /ocr 拿带坐标的文本框。用 RapidOCR 而不是 Go 侧
# 装 ONNX 的原因：review-lab 三轮反标的规则（赛季正则、导航词表、
# N/N 计数器）全是在 RapidOCR 的输出上调出来的，换引擎等于换词表。

FROM python:3.12-slim

ENV PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    UPLOAD_DIR=/data/uploads \
    MAX_SIDE=2000

WORKDIR /srv

COPY requirements.txt .
RUN pip install -r requirements.txt

COPY app.py .

# 图片卷挂 /data/uploads（跟 api 容器同一份 uploads）
VOLUME ["/data/uploads"]

EXPOSE 8000

HEALTHCHECK --interval=30s --timeout=5s --start-period=40s --retries=3 \
  CMD python -c "import urllib.request as u; u.urlopen('http://127.0.0.1:8000/health', timeout=4)" || exit 1

# uvicorn 单进程：模型只有一份，多 worker 会把 8MB session 复制 N 份，
# 并发靠 worker 那边的连接排队就够。
CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000"]