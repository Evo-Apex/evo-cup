#!/usr/bin/env bash
# fix-ocr-sidecar.sh — 给生产 compose 补 ocr-sidecar 服务（波 P121.2）。
#
# 背景：v35.19.9 首跑 auto=0——生产 compose 是 v34.0.0 铺设包的，里面没有
# ocr-sidecar 服务，api 容器解析 ocr-sidecar 这个 DNS alias 失败，960 张图
# OCR 全死，全员 no-ocr（docs/PREAUDIT.md 事故记录）。release.yml 只构建
# api/web 两个镜像，ocr 镜像不在 ghcr，只能服务器本地 build（tools/ 在）。
#
# 幂等：compose 里已有 ocr-sidecar 就跳过插入，直接走到 up。
# 用法（服务器上）：
#   cd /www/wwwroot/www.apexcup.xyz
#   curl -fsSL -o /tmp/fix-ocr.sh https://raw.githubusercontent.com/YtMour/ApexNexus/main/deploy/fix-ocr-sidecar.sh
#   bash /tmp/fix-ocr.sh
# 或 COMPOSE_DIR=/path/to/compose bash fix-ocr-sidecar.sh
set -euo pipefail

DIR="${COMPOSE_DIR:-$PWD}"
COMPOSE="$DIR/docker-compose.yml"
[ -f "$COMPOSE" ] || { echo "× $DIR 下没有 docker-compose.yml"; exit 1; }

cp "$COMPOSE" "$DIR/docker-compose.yml.bak-$(date +%F-ocr)"

if grep -q 'ocr-sidecar:' "$COMPOSE"; then
  echo "= compose 已有 ocr-sidecar，跳过插入"
else
  python3 - "$COMPOSE" <<'PY'
import re, sys

p = sys.argv[1]
src = open(p, encoding='utf-8').read()

block = '''  # ---- 波 P110：截图预审 OCR sidecar（P121.2 补进生产） ----
  # 无状态，只做图 URL 进 / 带坐标文本框出；挂了不判死整条管线，
  # 只是落 no-ocr 低置信档。卷跟 api 同一份 uploads，只读。
  ocr-sidecar:
    image: apexnexus-ocr:local
    build:
      context: ./tools/ocr-sidecar
      dockerfile: Dockerfile
    container_name: apexnexus-ocr
    environment:
      UPLOAD_DIR: /data/uploads
      MAX_SIDE: "2000"
      DETECT_LIMIT: "800"
    restart: unless-stopped
    volumes:
      - apexnexus-uploads:/data/uploads:ro

'''

env_block = '''      PREAUDIT_OCR: http://ocr-sidecar:8000
      PREAUDIT_UPLOAD_DIR: /app/uploads
'''

if 'PREAUDIT_OCR' not in src:
    if '      PORT: "8080"\n' not in src:
        sys.exit('× api 服务里找不到 PORT: "8080" 锚点，手工加 PREAUDIT_OCR 两行')
    src = src.replace('      PORT: "8080"\n', '      PORT: "8080"\n' + env_block, 1)

src, n = re.subn(r'(?m)^volumes:\n', block + 'volumes:\n', src, count=1)
if n != 1:
    sys.exit('× 找不到顶层 volumes: 锚点')
open(p, 'w', encoding='utf-8').write(src)
print('= 插入 ocr-sidecar 服务 + PREAUDIT env 两行')
PY
fi

cd "$DIR"
if [ ! -f "$DIR/tools/ocr-sidecar/app.py" ]; then
  echo '= tools/ocr-sidecar 不在（老 zip 铺设包没带），从 raw 拉三个文件'
  mkdir -p "$DIR/tools/ocr-sidecar"
  for f in Dockerfile app.py requirements.txt; do
    curl -fsSL -o "$DIR/tools/ocr-sidecar/$f" "https://raw.githubusercontent.com/YtMour/ApexNexus/main/tools/ocr-sidecar/$f"
  done
fi
echo '=== build + up ocr-sidecar（首跑 pip 装 onnxruntime，几分钟）==='
docker compose up -d --build ocr-sidecar
echo '=== 重建 api 带上 PREAUDIT_OCR env ==='
docker compose up -d --no-deps api

echo '=== api 容器里解析 ocr-sidecar ==='
docker exec apexnexus-api getent hosts ocr-sidecar || {
  echo '× alias 还解析不到——docker network 没对上，docker network connect 一下'
  exit 1
}

echo '=== uploads 卷里几张图 ==='
docker run --rm -v apexnexus_apexnexus-uploads:/d alpine sh -c 'find /d -type f | wc -l' || true

cat <<'DONE'

--- 完事。回 /admin/preaudit 点「全部重算」，约 12 分钟。
    完事看三个数：可直接通过该回 226 上下，队列筛 auto 不再空，
    error_reason 非零行数该从 487 掉到个位数。
DONE