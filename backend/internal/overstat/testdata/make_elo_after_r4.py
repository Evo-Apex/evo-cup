"""用 evocup_r4.py 重算 overstat/testdata 的示例赛，重写 elo_after.csv 标准答案。

口径：
- teams.csv 的 placementArray 给逐局名次，s = (20 − 名次) / 19；
- game1-6.csv 逐局行转 R4 rows（Downs=击倒、Time=生存秒）；
- 赛前状态取 elo_before.csv（ever_top = 最高分 ≥ 2400）；
- 变动取 round(delta, 2)，分数 = 赛前 + 变动，最高分 = max(赛前, 分数)；
- 没上场的人整行抄 elo_before。
"""
import csv
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, r"C:\Users\YM\Downloads\EVO_CUP_R4_W1")
import evocup_r4  # noqa: E402


def read_rows(name):
    with open(HERE / name, encoding="utf-8-sig") as fp:
        return list(csv.DictReader(fp))


teams = read_rows("teams.csv")
game_rows = [read_rows(f"game{g + 1}.csv") for g in range(6)]
# 逐局名次按 Go 的口径从行里排：队伍得分取队内最大 Score，排序键 = 得分−击杀 降序、活得久为先。
# 总表的 placementArray 是累计 standings，不能当逐局名次用。
place = {}
for g in range(6):
    agg = {}
    for r in game_rows[g]:
        t = agg.setdefault(r["Team Name"], dict(score=0, kills=0, survival=0))
        t["score"] = max(t["score"], int(r["Score"]))
        t["kills"] += int(r["Kills"])
        t["survival"] = max(t["survival"], int(r["Time"]))
    order = sorted(agg, key=lambda t: (-(agg[t]["score"] - agg[t]["kills"]), -agg[t]["survival"]))
    for i, t in enumerate(order):
        place[(g, t)] = i + 1
n = len(teams)
rows = []
for g in range(6):
    for r in game_rows[g]:
        rows.append({
            "id": r["Player Id"], "name": r["Player Name"], "team": r["Team Name"], "game": g + 1,
            "s": (n - place[(g, r["Team Name"])]) / (n - 1),
            "kills": int(r["Kills"]), "damage": int(r["Damage"]), "knocks": int(r["Downs"]),
            "assists": int(r["Assists"]), "revives": int(r["Revives"]), "survival_seconds": int(r["Time"]),
        })
before = read_rows("elo_before.csv")
state = dict(model=evocup_r4.MODEL, settled_ids=[], players={})
for b in before:
    state["players"][b["选手编号"]] = dict(
        games=int(b["累计局数"]), rating=float(b["分数"]), ever_top=float(b["最高分"]) >= 2400, events=0)
_, ledger = evocup_r4.settle(state, dict(event_id="示例赛1", rows=rows))
# 上了场但 before 表里没有的新编号：赛前按引擎默认 2400 / 0 局。
known = {b["选手编号"] for b in before}
extras = [pid for pid in ledger["players"] if pid not in known]
for pid in extras:
    before.append({"选手编号": pid, "选手": pid, "战队": "", "分数": "2400.00", "累计局数": "0", "最高分": "2400.00"})
lines = []
for b in before:
    pid = b["选手编号"]
    x = ledger["players"].get(pid)
    if x is None:
        lines.append([pid, b["选手"], b["战队"], b["分数"], "", b["分数"], b["累计局数"], b["最高分"], "示例赛1"])
        continue
    delta = round(x["delta"], 2)
    score = float(b["分数"]) + delta
    best = max(float(b["最高分"]), score)
    games = int(b["累计局数"]) + x["games"]
    lines.append([pid, b["选手"], b["战队"], b["分数"], f"{delta:+.2f}", f"{score:.2f}", str(games),
                  f"{best:.2f}", "示例赛1"])
with open(HERE / "elo_after.csv", "w", encoding="utf-8-sig", newline="") as fp:
    w = csv.writer(fp)
    w.writerow(["选手编号", "选手", "战队", "赛前分数", "变动", "分数", "累计局数", "最高分", "截至"])
    w.writerows(lines)
print("rows", len(lines), "settled", sum(1 for l in lines if l[4]))