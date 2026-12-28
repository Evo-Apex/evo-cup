"""把 evaluator_cases.json（v6 对照）转成 R4 单局合成赛，用 evocup_r4.py 出标准答案。

合成口径：
- 每队按 avg_place 升序重排成 1..n 的名次（原值是跨局平均，R4 要逐局名次）；
  s = (n − 名次) / (n − 1)，Go 侧用 AvgPlace=名次 + nTeams=n 还原同一个 s。
- 六项数据直接拿每局平均当单局值；差值分位 = 本人 − 同队单局均值（只有一局）。
- KP：python 的 n 是「本人出场局的队伍击杀合计」= 同队六项均值 kills 之和，
  Go 侧写进 KPProtectN；参与率写进 KP。
- W：R4 的 step 不乘系数，Go 侧乘；所以期望 delta = weight × python delta。

输出 testdata/evaluator_cases_r4.json：[{teams, weight, delta[], performance[]}]。
"""
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, r"C:\Users\YM\Downloads\EVO_CUP_R4_W1")
import evocup_r4  # noqa: E402

cases = json.loads((HERE / "evaluator_cases.json").read_text(encoding="utf-8-sig"))
FIELDS = ("kills", "dmg", "knocks", "assists", "revives", "survival")
out = []
for ci, c in enumerate(cases):
    players = c["players"]
    team_place = {}
    for p in players:
        team_place.setdefault(p["team"], []).append(p["avg_place"])
    team_avg = {t: sum(v) / len(v) for t, v in team_place.items()}
    order = sorted(team_avg, key=lambda t: (team_avg[t], t))
    place = {t: i + 1 for i, t in enumerate(order)}
    n = len(order)
    rows = []
    team_kills = {t: 0.0 for t in order}
    for p in players:
        team_kills[p["team"]] += p["kills"]
    for idx, p in enumerate(players):
        rows.append({
            "id": str(ci) + ":" + p["team"] + ":" + str(idx),
            "name": p["team"],
            "team": p["team"],
            "game": 1,
            "s": (n - place[p["team"]]) / (n - 1),
            "kills": p["kills"], "damage": p["dmg"], "knocks": p["knocks"],
            "assists": p["assists"], "revives": p["revives"], "survival_seconds": p["survival"],
        })
    state = dict(model=evocup_r4.MODEL, settled_ids=[], players={})
    for idx, p in enumerate(players):
        state["players"][str(ci) + ":" + p["team"] + ":" + str(idx)] = dict(
            games=p["games"], rating=p["rating"], ever_top=p["ever_top"], events=0)
    event = dict(event_id=ci, rows=rows)
    _, ledger = evocup_r4.settle(state, event)
    deltas = []
    perfs = []
    for idx, p in enumerate(players):
        line = ledger["players"][str(ci) + ":" + p["team"] + ":" + str(idx)]
        deltas.append(line["delta"])
        perfs.append(line["P"])
    out.append(dict(teams=n, weight=c["weight"], delta=deltas, performance=perfs))
(HERE / "evaluator_cases_r4.json").write_text(json.dumps(out, ensure_ascii=False), encoding="utf-8")
print("cases", len(out))