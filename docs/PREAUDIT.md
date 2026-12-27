# 选手截图预审（波 P110）

OCR + pHash/NCC 分析选手提交的段位截图，给审核员做**预分流**，不是自动判决。
口径来自 650 个用户 / 951 张图 / 三轮人工反标出来的 77 条判决。

```
选手提交两张截图
  rank 槽  上赛季排位数据页
  hist 槽  历史段位勋章墙
        │
        ▼
  ┌─────────────────────────────────────────┐
  │  ocr-sidecar (Python, RapidOCR PP-OCRv4) │  图 URL 进
  │  POST /ocr -> 带坐标的文本框出            │  {text, box[4], score}[]
  └─────────────────────────────────────────┘
        │
        ▼
  ┌─────────────────────────────────────────┐
  │  preaudit.Engine (Go)                    │
  │   1. pHash 8x8 + NCC 96x96  → 同图判定   │
  │   2. 五路投票 → 判型 career/badge-wall   │
  │   3. 赛季正则 → 赛季号 + 模式家族         │
  │   4. 硬规则 + 软信号 → 置信度             │
  │   5. 分档 auto/fast/look/manual          │
  └─────────────────────────────────────────┘
        │
        ▼
  preaudit_results (JSONB) ──┬── 选手审核行内徽章
                             ├── /admin/preaudit 队列 + 带框图
                             └── preaudit_verdicts ── 密钥导出训练对
```

## 为什么 OCR 是 Python 而不是 Go

词表不是引擎无关的。赛季正则、勋章墙导航词、N/N 计数器的阈值，全是在
RapidOCR 的输出上调出来的 —— 换引擎等于换词表，77 条反标要重跑一遍。
所以 sidecar 只做「图 → 带坐标的框」这一件事，无状态，随时可以杀。

Go 侧不装 ONNX 的第二个原因是静态编译：`x/image/webp` 是纯 Go 的 Blender
移植版，pHash 和 NCC 都不需要 cgo，worker 能直接 `go build` 出来扔进容器。

## 目录

| 路径 | 是什么 |
| --- | --- |
| `backend/internal/model/preaudit.go` | 三张表：结果 / 判决 / 密钥 |
| `backend/internal/preaudit/image.go` | 解码、pHash、NCC、读图（含扁平路径回退） |
| `backend/internal/preaudit/engine.go` | Settings + 判型 + 规则 + 置信度 + 分档 + 高亮框 |
| `backend/internal/preaudit/runner.go` | 批处理 + 队列查询 + 统计 |
| `backend/internal/service/preaudit.go` | service 层：设置 / 判决 / 密钥 / 训练导出 |
| `backend/internal/httpapi/preaudit_handlers.go` | 后台 10 条 + 密钥拉取 2 条 |
| `backend/cmd/preaudit-worker/` | 批处理二进制（`-loop` 常驻） |
| `backend/cmd/preaudit-selftest/` | 拿本地语料验引擎，不碰数据库 |
| `tools/ocr-sidecar/` | Python sidecar + Dockerfile |
| `frontend/src/admin/components/PreauditKit.tsx` | 徽章 + 详情块 + 带框截图 |
| `frontend/src/admin/pages/Preaudit.tsx` | `/admin/preaudit` 队列 / 阈值 / 密钥 |

## 四档分流

477 人全量跑批（生产引擎 v2.6），77 人已有人工判决：

| 档 | 判定 | 人数 | 占比 | 已审 | 错 | 审核员动作 |
| --- | --- | --- | --- | --- | --- | --- |
| `auto` | 置信度 >= 88 且无规则命中 | 230 | 48.2% | 19 | **0** | 直接过 |
| `fast` | 置信度 >= 74 | 119 | 25.0% | 7 | **0** | 略缩图扫一眼 |
| `look` | 五路投票分歧 | 64 | 13.4% | 19 | **0** | 打开图看 |
| `manual` | 同图 ∨ 规则命中 ∨ 两槽同型 | 64 | 13.4% | 32 | **0** | 逐条对 |

`auto` 那 48.2% 是预审的全部价值 —— 一半用户不用看图。

审核员真正要花时间的是 `manual`：32 人里有 12 例同图、5 例两槽都非排位模式、
5 例两槽都是生涯页。同图那一类最省事，两张图并排一眼就完。

分档阈值的来历（review-lab 侧的单调性验证）：

| 档 | 判定 | 人数 | 实测错误率 |
| --- | --- | --- | --- |
| `auto` | 置信度 >= 88 | 247 | **0%**（20 人 0 错） |
| `fast` | 置信度 >= 74 | 27 | 0%（3 人 0 错） |
| `look` | 五路投票分歧 | 146 | **12%**（24 人 3 错） |
| `manual` | 同图 ∨ 规则命中 ∨ 分歧且小图 | 57 | **57%**（30 人 17 错） |

错误率随档位递增，没有交叉 —— 这是分档有效的证据。

## 两条按 kind 组合判的规则

`career + career` 和 `empty + empty` 是拿 kind 组合交叉表反查出来的：

| kind 组合 | 全量 | 已审判决 | 含义 |
| --- | --- | --- | --- |
| career + badge-wall | 149 | 9 过 1 驳 | 标准提交 |
| career + other | 46 | 2 过 2 驳 | |
| **career + career** | **24** | **5 驳 1 过** | 两张都是生涯页，勋章墙没有 |
| **empty + empty** | **13** | 2 驳 6 过 | 两槽 tiebreak 都走到兜底 |
| badge-wall + career | 7 | 4 过 | 槽放反了，可互换 |

`career + career` 只认「两槽都是」不认「hist 是」——
`badge-wall + career` 那 7 例是槽放反了，可互换，压 manual 会误伤。
`empty` 不是「空图」，mew 的 rank 槽 86 行字读出来了，只是既无赛季行也无
计数器也无硬词，tiebreak 走到底。

## 同图为什么是硬拦截而不是扣分

第一轮踩过：`100% 可直接通过` 和 `两槽同图` 两枚徽章并排出现在同一张卡上。

原因是同图走软信号扣 6 分，100 − 6 = 94 仍然 >= 88，留在 auto。

已审的 12 个同图用户里驳回 7 / 通过 5（58%，基线是 26%）—— 是**压力向下的
信号，不是驳回理由**：

- 通过：KNOX（81 行完全相同）、305（32）、C1ouD（82，繁体 `赛季30:横分赛`）、MiNorLin、test —— 两张一样的图算一份排位证据
- 驳回：ikun2542（30 vs 31）、rapeterwu（31破译天机 vs 30诸神烙印）、beokayyy、manfall1、Beiyu、GGbonddd、Suzuka

所以 `Engine.Tier` 第一行就是同图硬拦截：

```go
if dup { return model.PreauditTierManual, "人工细看" }
```

外加 `cf = min(cf, dupCapConf)`（默认 50）双保险。

## 高亮框

审核员点开图，第一眼要找的是四件事：赛季行在哪、排位表头在哪、右上角
拥有数是多少、有没有勋章墙侧边栏。框就是给这四件事的。

| kind | 颜色 | 含义 |
| --- | --- | --- |
| `season` | 红 `#f0506e` | 赛季行 `第30赛季：排位` |
| `rank-header` | 绿 `#3fb950` | 排位表头 |
| `counter` | 黄 `#d29922` | `N/N` 拥有数（两数相等才算） |
| `nav` | 蓝 `#58a6ff` | 勋章墙侧边导航（只框前 4 个） |
| `career` | 黄 `#e3b341` | 账号等级 / 经验值（只框前 3 个） |
| `tp-app` | 紫 `#bc8cff` | 第三方 app |

坐标归一化到 0-1，前端画在 `<svg viewBox="0 0 1 1" preserveAspectRatio="none">`
上 —— 缩略图和全图共用一份数据，`preserveAspectRatio="none"` 是必须的，
img 是 `object-cover` 铺满的，svg 得跟着一起拉伸才对得上。

默认只显示 5 个要害框（`season` / `rank-header` / `counter` / `nav` / `career`），
点开才全显示 —— MiNorLin 那张 135 行的拼接长图全铺开就是一片糊。

## 起起来

### 生产（docker compose）

```bash
docker compose up -d ocr-sidecar
docker compose exec api ./preaudit-worker          # 或者 -loop 3600 常驻
```

`ocr-sidecar` 只读挂 `apexnexus-uploads` 卷，不开宿主端口，只有 api 容器打它。

### 本机验引擎（不碰数据库）

```bash
# 1. 起 sidecar，图指向本地语料
cd tools/ocr-sidecar
UPLOAD_DIR="D:/ApexNexus/.tmp/review-lab/corpus" \
  python -m uvicorn app:app --port 8123

# 2. 跑已知案例
cd ../../backend
PREAUDIT_OCR="http://127.0.0.1:8123" \
PREAUDIT_UPLOAD_DIR="D:/ApexNexus/.tmp/review-lab/corpus" \
  go run ./cmd/preaudit-selftest -v KNOX ikun2542 beokayyy rapeterwu

# 3. 全量回归
... go run ./cmd/preaudit-selftest -all -json /tmp/all.json
```

### 拉训练数据

后台 `/admin/preaudit` → 密钥 → 新建，然后：

```bash
curl -H "X-Preaudit-Key: pa_xxx" \
  "$BASE/api/v1/preaudit/training/export?limit=5000" \
  | jq '.items[] | {userId, decision, note, confidence, tier, rules}'
```

`?since=2026-12-01T00:00:00Z` 按判决时间切，`?status=rejected` 只看驳回。
`GET /api/v1/preaudit/training/manifest` 是自描述清单，脚本先打它。

## 已知坑

1. **`decodeImage` 的 webp 分支**。webp 和 png 合成一个分支后，webp 走了
   `png.Decode`，报 `not a PNG file`。951 张语料里只有 .png 的那批能读，
   .webp 全静默变成「槽为 nil」→ 置信度 100% → 全落 auto。跑三轮才浮出来。

2. **`resizeGray` 的 `PixOffset`**。写成 `y0 * src.PixOffset(x0, y0)` 多乘了
   一个 `y0`，越界 panic。`PixOffset` 是绝对坐标不是行内偏移。

3. **赛季正则必须双向**。游戏内是 `第30赛季：排位`，OCR 常读成 `赛季30:分赛`。
   只认前一个方向时 HoseaYoung 整行匹配不上 → 当成「没有赛季行」→ 再当成
   「有赛季但非排位」→ 三个通过的被误判。

4. **`scan()` 是三态**。`(0,"",None)` 是「没找到赛季行」，不是「有赛季但非排位」。
   混起来产生 99 个假的「两槽都非排位」。

5. **扁平路径回退**。语料导出工具把 `uploads/<kind>/<name>.webp` 拍平成
   `<dir>/<name>.webp`。Go 和 sidecar 两边都要有回退，少一边就是「一边读得到
   一边读不到」。

6. **`kind_v25.py` 判型器有 62% 勋章墙污染**，没启用，留档在 review-lab。
   Go 侧的 `tiebreak` 是重写版，用「导航词数 >= badgeNavN」做门槛而不是投票。

7. **`image/png` 的注册 import**。清理 `image/gif` 时顺手删了 `"image/png"`，
   标准库的注册是 import 副作用 —— 141 张 png 全变 `unknown format`，槽判型
   整条空转，置信度 100% 全落 auto。951 张里 png 141 + jpeg 67 共 208 张静默失败。

8. **扣分按槽扣了两遍**。review-lab 是「按用户扣一次，取最差槽」，我写成每槽
   各扣。双槽都分歧扣 60，100 掉到 40，整个语料挤在 38/48 两档，分档失去意义。
   赛季因子是唯一按槽扣的（只有 rank 槽该是排位数据）。

9. **图读失败让槽判型整条废掉**。改成 OCR 先跑（sidecar 回传宽高存
   `Engine.dims`），Go 解不出像素就跳过 pHash/NCC，槽判型照完。
   降级丢的是同图信号，不是结论。

## 接线时的坑

10. **`GET /admin/preaudit/:userId` 路由漏注册**。只注册了 `:userId/recompute`
    和 `:userId/verdict` 两个 POST，前端弹窗打 GET 拿到 404。静态段
    （`/summary` `/stats`）必须排在 `:userId` 前面，gin 才优先匹配。

11. **`QueueItem.Verdict` 被 gorm 当成关联关系**。它是结构体指针，gorm 解析
    struct 时找不到外键就报
    `invalid field found for struct ... field Verdict: define a valid foreign key`，
    整条队列查询 500。加 `gorm:"-"` —— `Scan` 只认列名，不走关联。

12. **`Stats()` 里 `type row struct { Rules []string }`**。`Find` 扫裸 slice
    报 `unsupported data type: &[]`。改成在 SQL 里数完：
    `jsonb_array_length(coalesce(rules,'[]'::jsonb)) AS rule_n`。

13. **`agreement` 算的是通过率不是错误率**。原来是 `(判决数 - 驳回数) / 判决数 * 100`
    —— 4 条判决 3 条驳回就显示 25%，看着像分档崩了，其实只是抽样里驳回多。
    拆成两个方向：

    | 字段 | 含义 | 方向 |
    | --- | --- | --- |
    | `autoBad` / `autoTotal` | auto+fast 档里驳回的数量与总数 | 越低越好 |
    | `manualBad` / `manualTotal` | look+manual 档里驳回的数量与总数 | 越高越好 |

    预审的全部价值就是「这两档能不能闭眼过」，所以 `auto` 那两个才是核心指标。

14. **`duration_ms` 和 `ocr_version` 没落库**。`Analyze` 里没记计时，
    `ocrClient.ocr` 的返回值没带 sidecar 的 `version`。出回归时要能一眼看出
    「这批结果是哪版 OCR 出的」。

15. **nav 框把正文句框了**。侧边栏正文里有一句 `账户等级徽章上。` 含导航词
    `账户等级`，框住就是一块长条糊在图上。判据用「无句末标点」而不是「够短」：
    真导航词最长 6 字（急救队友次数），但那句正文刚好 8 字，按长度卡会把
    7-8 字的合法标签一起挡掉。标点才是分界。

16. **设置字段前后端各自漂移**。后端 `Settings()` 出 35 键、`saveSettings`
    白名单 35 键，前端 `INT/LIST/TEXT_FIELDS` 只有 31 —— `careerTokens`
    `nonRankedModes` `ocrTimeout` `workers` 四个改了没界面调。加一段脚本对
    `GET /settings` 的键集合和前端三个数组做 diff，别再靠眼数。

17. **`gorm` 推的列名跟 Select 出的对不上，静默零值**。`QueueItem` 的
    `RankURL` / `HistURL` / `SubmAt` 没写 `column:` tag，gorm 从字段名推出
    `rank_url` / `hist_url` / `subm_at`，而 `Queue()` 的 Select 出的是
    `u.rank_screenshot_url` / `u.history_rank_screenshot_url` / `u.created_at`。
    **一个都对不上，三个全扫成零值，不报错不警告**。生产上的形状很怪：
    截图全空但 `rankSlot.url` 有值 —— 因为图走 `row` 的扁平字段、框和结论走
    `pr.rank_slot` 那个 jsonb（列名恰好对得上）。图本身 HTTP 200、
    264158 字节、`RIFF/WEBP/VP8` 头正常，`-thumb.webp` 也在。
    跟坑 16 是一对：一个前后端漂移，一个 ORM 列名漂移，**都是「工具替你做了
    决定，只在一个地方告诉你」**。

18. **`ocrVersion == ""` 不是「图里没字」，是 sidecar 没回话**。`oneSlot` 里
    `oerr` 只被用来把 `boxes` 置 nil 就丢掉了，然后 0 个 box 照样走 tiebreak
    落到 `empty`。两个 `empty` 撞中「两槽都判不出型」这条硬规则 ——
    详见下面那一节。

## 生产第一轮暴露（波 P117.1）

v35.19.0 上线当天，爸爸打开后台两个页面：预审界面截图全空、没有分页；选手审核页
所有用户一律 70% 人工细看。三个独立 bug，全是本地自测抓不到的形状 ——
自测走的是 `phash_report.json` 的扁平语料 + 本机 sidecar，生产走的是
`users` 表的两列 URL + 容器里的 sidecar。

**截图全空**是坑 17。生产 API 上最直接的证据：

```
rankScreenshotUrl        = ''                          ← QueueItem 顶层空
historyRankScreenshotUrl = ''
rankSlot.url             = '/uploads/rank-proof/…'     ← jsonb 里有值
```

**没有分页**是前端 `limit=50` 写死、没有 offset 也没有翻页控件，`total` 后端老实
返回了 652 但没人用。「没有分页」准确说是「没有第二页」—— 数据只取了 50 条。

**全 70% manual** 是坑 18 加上 `oneSlot` 吞掉 `oerr`：

```
stats: total 387 · byTier {'manual': 387} · ruleHits 387
rules: ["两槽都判不出型"]   confidence: 70   ocrVersion: ""   errorReason: ""
```

70 拆得开：`fewLines 14 + soloWeak 8 + penNoSeasonR 8`。两个槽都 `empty` →
撞中硬规则 → manual。**这跟下面「教训」里那次 381 个 look 48% 是同一个根因的
两次现形**：上次是本地 review-lab、`solo`/`fewLines` 口径还是旧的，无 OCR 的槽
落到 look 48%；这次是生产 v2.6，多了「两槽都判不出型」硬规则，同样一批无 OCR
的槽被推进 manual。**结果长得都还挺合理** —— 这才是最阴的地方。

修法三层：

1. `oneSlot` 记住 `ocrDead`，槽 kind 标成新的 `no-ocr` 而不是 `empty`。这一步顺带
   修掉两个连带的错扣：`soloWeak` 的 case 列表不含 `no-ocr`，不再白扣 8 分；
   硬规则那条只认 `empty`，不再命中。
2. `Tier` 加 `ocrDead` 参数，**落 look 不落 manual**。manual 是「规则抓到了东西，
   逐条对」，这里是证据缺失、规则一条都没抓到。落 look 之后审核员的工作量等于
   没上预审，而不是被推进细看档挨个查。同图硬拦截排在 `ocrDead` 前面，
   优先级更高 —— 同图是「有证据说明只交了一份」。
3. `Analyze` 末尾把被吞的 `oerr` 写进 `errorReason`：
   `OCR sidecar 无响应——本条只有图没有文字结论`。

**验证**。把 `PREAUDIT_OCR` 指向废端口 8999 打 60 人：

| | auto | fast | look | manual |
|---|---|---|---|---|
| 改前（生产实际） | 0 | 0 | 0 | **60** |
| 改后 | 0 | 0 | **59** | 1 |

那唯一的 manual 是 `305` 的铁同图 —— 同图 > no-ocr，顺序对。11 秒跑完（没 OCR，
纯 Go 解码）。

全量 477 人回归：

| 轮 | auto | fast | look | manual | 已审错判 | 477 人档位差 |
|---|---|---|---|---|---|---|
| v5（P117 原版） | 230 | 119 | 64 | 64 | 0 | — |
| v6（P117.1） | 230 | 119 | 64 | 64 | 0 | **0 人** |

逐人比对 477 条，档位和置信度变化都是 0 —— no-ocr 那条路径只在 OCR 真挂时才进，
正常轮次完全透明。

## 判型表：读 219 个失败槽读出来的（波 P118）

### 先量缺口

954 个槽（477 人 × 2）里，规则判型失败 484 个：

```
rank 槽：career 266 · crop-guess 160 · empty 31 · badge-wall 8 · other 7 · (空) 3 · mixed 2
hist 槽：badge-wall 158 · other 133 · empty 81 · crop-guess 51 · career 38 · mixed 14
```

297/477 人至少一槽失败，其中 **199 个落在 auto / fast 被放过**。行数分布是双峰的：
`0-30 行 465 槽` 对 `60-135 行 458 槽`，中间 40-50 只有 28 个 —— 勋章墙和数据页两类，
没有过渡。

### crop-guess 不是「裁切」

名字骗人。它是 `tiebreak` 的第 5 条：

```go
hasCareer := hard > 0 && prog >= 1
...
if sh != nil && sh.Season > 0 { return "crop-guess" }   // 第 5 条
```

意思是「**有赛季行、但 hasCareer 不成立**」，而 `hasCareer` 是 `hard>0 && prog>=1`
的 AND。

99 个 crop-guess 槽的 ratio 中位数 1.67、只有 3 个 > 2.6 —— 跟超宽（color 那一路
投 crop-guess 的那条）半点关系没有。78 行的生涯页大页被判「裁切了只能猜」。

### prog 表只有 3 个词

```go
CareerTokens: []string{"数据", "账户进度", "帳戶進度"},               // prog，要 ≥1
CAREER_HARD:  []string{"账号等级", "帳戶等級", "经验值：", ...},        // hard，要 >0
```

305 那张图是证据（1391×1683，已审 approved）。图里明摆着「阵亡 167」
（`CAREER_HARD` 本来就认）、「赛季伤害 113,559」「击杀/阵亡比 1.43」，可那 3 个
prog 词一个都没出现 —— AND 直接挂掉。

### token 要单字，别写复合词

图里的 label 是**两行**的：

```
赛季
比赛
152
```

OCR 分三行读出来，所以 `赛季比赛` `赛季伤害` `赛季击杀` 这种复合写法永远撞不上。
`countTokens` 是子串匹配、一行只记一次（`break`），单 token 才对。

### OCR 噪声变体

同一个词一张图里能出好几种写法：

| 正字 | OCR 变体 |
| --- | --- |
| 账号等级 | 号等级 / 號等级 / 悵號等级 / 号號等级 / 帳号等级 |
| 账号进度 | 号進度 / 號進度 / 悵號進度 / 号號進度 |
| 大逃杀 | 大逃殺 / 大逃毅 |
| 胜利 | 勝利 / 膀利 / 膦利 |
| 数据 | 數據 / 統計敷據 |

`統計敷據` 是「统计数据」五个字错三个。这些是标注 219 个槽一条条读出来的，不是猜的。

### 12 个纯英文槽：规则 0/12

`111331` 的 rank 槽 33 行全是英文：

```
SEASON3O:RANKED | SEASON'S ×3 | GAMES | WINS | TOP5S | DAMAGE | KILLS
HIGHEST4,963 | DEATHS743 | AVG698.2 | K/DR1.22
```

hist 槽 12 行也是英文：`RANKEDSEASON30` / `DisplaysyourRankedSeason30Tierbadge` /
`NODATA`×4。两个都判 `empty` → 撞中「两槽都判不出型」硬规则 → manual 84%。

全量扫下来纯英文页 12 槽占 2.9%，但 **12/12 全部判型失败**（`empty 10` / `other 2`）。
`SEASON3O` 的 `3O` 是字母 O、`SEASON3I` 的 `3I` 是 31 —— 赛季正则
`(?:第?\s*(\d{1,2})\s*赛季|赛季\s*(\d{1,2}))` 要求中文「赛季」，一个都捞不到。

顺带读出来一件事：`POS:` / `ANG:` / `VEL:` **各占一行、值在下一行** —— 这是 Overstat
的水印。之前正则写 `^(POS|ANG|VEL|DMG)[:：]` 命中 0，就是因为后面没有冒号跟值。

### 新表的效果

| | 值 |
| --- | --- |
| 失败槽翻成有 career 证据 | 92 个 |
| 已成功的槽被误翻 | 0 |
| 本地原图核过 | 92/92 文件在，抽 2 张看过 |

贡献最大的 token：`前5名` 162 次 / `比赛` 111 / `大逃杀` 45 / `號等级` 26 / `大逃毅` 17。

477 人全量回归：判型变化 166 槽，

| | auto | fast | look | manual | 已审 bad 落档 |
|---|---|---|---|---|---|
| v6 | 230 | 119 | 64 | 64 | `{'manual': 8}` |
| v7 | 226 | 106 | 61 | 84 | `{'manual': 8}` |

8 个已审 bad 逐人 `manual→manual`、置信度一个没动。规则命中面：`两槽都是生涯页 24→52`、
`两槽都判不出型 13→8`、`破天機 0→1`（繁体变体第一次命中）。

**manual +20 不是退化**。这 20 个之前 rank 槽判 `crop-guess`，规则要两个都是 `career`
才走得到——判型错了，规则压根没机会命中。

**一个连带的发现**：`nemox` 的 auto 92→look 70 掉 22 分，`rules` 空、`sugg` 还写着
「两槽证据齐全」。拆开是 `penSplit 30`——rank 槽同时拿到 badge-wall 票和 career 票，
**单槽内部真分歧**。v6 时 `hard>0` 不成立所以 `Ballots["career"]` 根本没投，票只有一路，
分歧也就没算出来。判型修对之后这条扣分才第一次生效。

顺带一个坑：`zhouzhou8` 的 rank 槽 900×383 是**三个面板拼一张** —— 账号等级面板 +
生涯面板（`经验值：14563 / 28000`）+ 排位面板（`第 30 赛季：排位`）。OCR 只读出
`第30赛季：排位 | 账号等级 | 431 | 672 | 6.39K`，`经验值：` `总生涯等级 875/2000`
`阶级 2/4` 三个小字全漏 —— 而 `CAREER_HARD` 本来认 `经验值` 和 `总生涯等级`。
**判型失败的三分之一根本不是判型的问题，是 OCR 在小字上漏读**。

### 标注器的落法

这 219 个槽是一条条读出来的，不是调 prompt 调出来的。落法是**离线标注 → 产出规则**，
不是运行时调模型：

- 模型负责**客观事实** —— 这张图是什么、赛季数字是几、哪些行是第三方悬浮窗
- 规则和人审负责**该不该驳** —— 业务判断
- 泛化来自预训练，不靠 6 个样本归纳

运行时那一层（`Enricher` 接口 + `agree` / `rescued` / `disagree` 三级信号）另算。
disagree 的价值在于「模型说是勋章墙、规则读不出」是一条具体线索，而
`两槽都判不出型` 只是「没证据」—— 审核员看到前者知道去查什么。

## 全部重算为什么是 504（波 P118.3）

爸爸在后台点「全部重算」，浏览器控制台一条 `504`。图不是从网上读的 —— `ocr-sidecar`
挂的是 `apexnexus-uploads:/data/uploads:ro`，`PREAUDIT_OCR` 指 `http://ocr-sidecar:8000`，
全程在 docker 网络里。**卡住的不是读图那一跳，是点按钮那一跳**：

```
浏览器 → Cloudflare → 源站 :48773 → nginx (web 容器) → api:8080
```

`POST /api/admin/preaudit/run` 是**同步**的，注释里自己写着「全量 951 张图走 sidecar
大概 8 分钟」。652 人全量必然撞上链路里某一层的响应超时。

排查时先怀疑 nginx，结果 `frontend/nginx.conf:285` 的 `/api/` location 早就设了
`proxy_read_timeout 3600s` —— 不是它。Cloudflare 源站超时的专用码是 **524 A Timeout**，
而浏览器拿到的是 504，两个码不是一回事：504 说明是链路上某一层「等上游」等出来的，
不是 CF 边缘的 524。api 端口 48880、web 48773 都不在 CF 的代理端口表里，所以进 CF
那一跳走的是 Tunnel。

- **修法：run 分同步/异步**。判据是「`force` + 没指定 userIds + 没 limit」三个条件
  同时成立 → 必然是全量重算 → 走后台返回 `{async:true, job:{id,...}}`；
  `limit:1` 那类抽查仍然同步。新增 `GET /admin/preaudit/run/:jobId` 给前端每 2 秒轮，
  `finished` 之后停。要显式压回同步传 `async:false`。

- **Runner 必须单例**。job 进度表挂在 `Runner` 上，而 `service.(*Preaudit).runner()`
  原来每次调用都 `NewRunner` —— 挂那儿等于每次查进度都是空表，永远 404。改成 `sync.Once`
  包一个包级单例。进度只放内存不落库：跑批十几分钟，重启丢一次重跑就行。

- **顺带修掉一个更老的 bug**。`Run` 里那个取消分支：

  ```go
  for _, c := range cands {
      select {
      case <-ctx.Done():
          log.Printf("[preaudit] 取消")
          break          // ← 只跳出 select，for 继续
      case sem <- struct{}{}:
      }
  ```

  `break` 在 `select` 里只跳 `select`。**504 之后 Go 把 request context cancel 掉，
  这里只打一行「取消」日志，循环照样把剩下几百个 goroutine 全启动跑完** —— 生产上
  「页面 504、库里写了 429 个、byTier 全是 look」就是这么来的。改成带 label 的
  `break queue`。异步那条传的是 `context.Background()`，浏览器刷新页面不会误杀。

- **`ProgressTick` 要 json tag**。`JobState.Last` 要序列化给前端，没 tag 就是
  `{"User":...,"Conf":...}` 这种 Go 字段名，前端读 `last.conf` 永远 undefined。

- **`go vet` 抓到的一个**：`JobProgress` 里 `out := *st` 把 `sync.Mutex` 复制了一份，
  copylocks 点这个名。锁挪到 `Runner.jmu` 上，`JobState` 变纯数据。

**验证**（本地 dev DB 7 人，sidecar 8123 真跑 OCR）：

```
① force=true         → 200 {async:true, job:{id:prea7f470..., scanned:7, finished:false}}
② 轮询 0→8 次        → done 0 0 0 0 0 1 5 6 7，finished=true，elapsed 6s
③ limit=1            → 同步 {scanned:1, done:1, duration:3.0s}
④ 不存在的 jobId     → 404「跑批任务不存在——可能进程重启过」
⑤ async=false        → 同步 {scanned:7, done:7, duration:5.45s, byTier:{auto:3, manual:4}}
⑥ 指定 userIds       → 同步 {scanned:1, duration:0.2s}
```

进度里最后三条正好是分析过的三个人：`ikun2542` manual 40%、`beokayyy` manual 10%
铁同图、`rapeterwu` manual 74%。

## 验证记录


`2026-12-27` 端到端跑通：dev 库塞 4 个真用户（knox / ikun2542 / beokayyy /
rapeterwu），sidecar 指本地 951 张语料。

```
worker -user <4 ids> -force        # v5
  beokayyy  manual  10%  铁同图   6 行
  ikun2542  manual  40%  近同图   双槽 76 行  第30赛季：排位 vs 第31赛季：排位
  knox      manual  50%  铁同图   两槽都是生涯页
  rapeterwu manual  74%  无 dup   两槽都非排位模式
```

knox 的详情返回：

```json
"rules": ["两槽都是生涯页", "两槽同一张图"],
"suggestions": [
  "两个槽是同一张图，只交了一份证据",
  "历史段位槽是生涯页，缺勋章墙",
  "两张都是生涯数据页，缺勋章墙"
],
"rankSlot": {"ballots": {"career": "career"}, "split": false, "width": 2559, "height": 1599}
```

训练导出（`?token=` 带 scope `training:read`）：

```
knox      approved  manual  50  铁同图
rapeterwu rejected  manual  74
ikun2542  rejected  manual  40  近同图
beokayyy  rejected  manual  10  铁同图
```

HTTP 层：

| 端点 | 结果 |
| --- | --- |
| `GET /admin/preaudit?limit=8` | total 168，按 pending + confidence 排序 |
| `GET /admin/preaudit/stats` | 7 条结果，auto 3 / manual 4，dup 3 |
| `GET /admin/preaudit/summary?ids=` | 4 人批量返回 |
| `GET /admin/preaudit/:userId` | knox 详情，人话建议 2 条，框 4+4 |
| `GET /admin/preaudit/settings` | 35 键，ocrBase 从 env 读到 |
| `POST /admin/preaudit/run` | 4 人重算全 manual |
| `GET /v1/preaudit/training/export` | 无密钥 401，带 `?token=` 200，4 条 |
| `GET /v1/preaudit/training/manifest` | 自描述清单 |

`training/export` 一条的完整形状：`userId` / `username` / `decision` / `note` /
`verdictAt` / `engineVersion` / `confidenceAt` / `tierAt` + 完整 result
（`confidence` / `tier` / `rules` / `softSignals` / `dupKind` / `dupNcc` /
`rankSlot` / `histSlot` 含全部 OCR 行）。

**教训**：跑批前必须先 `curl /health`。中途 `job_kill` 收 uvicorn 时把 sidecar
连带杀了，951 张全程 ConnectionRefused，跑出来 381 个 look 48% 全是无 OCR 的
产物 —— 结果长得还挺合理，不看进度条根本发现不了。

**这个坑生产上又现了一次**（波 P117.1）：同样是 sidecar 没回话，v2.6 的
「两槽都判不出型」硬规则把 387 人全推进 manual 档 70%，页面上一样的看不出异常。
所以 `no-ocr` 这个 kind 是必须的 —— 让「没证据」和「有证据说图里没字」在数据上
分得开，`errorReason` 也要写进去。