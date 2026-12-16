"""读制图人给的文件 → 出图要的数据。缺东西、对不上就停下，说清楚该问制图人什么，不猜、不补数。"""
import csv
import json
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
MODEL = HERE.parent / "design" / "Evo_Evaluator_v6.0" / "code"
LEGENDS = json.loads((HERE / "assets" / "legends.json").read_text(encoding="utf-8"))  # Overstat 的英文名 → 中文名
PLAYERS = 3  # 一队几个人
LOBBY = 20  # 一个房间最多几队，也是 ELO 规则里的满员队伍数
START = 2400.0  # 新选手的 ELO
PLACE_POINTS = [12, 9, 7, 5, 4, 3, 3, 2, 2, 2, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0]
NUM = {"Kills": "kills", "Damage": "dmg", "Downs": "knocks", "Assists": "assists", "Time": "survival", "Revives": "revives"}
TEAM_COLS = ["Team Name", "Score", "Kills", "placementArray"]
PLAYER_COLS = ["Player Name", "Player Id", "Team Name", "Score", "Legends", *NUM]
BRACKET = re.compile(r"^(.+?)\s*[(（\[【]\s*(.+?)\s*[)）\]】]$")


class Stop(SystemExit):
    """停下来问制图人。"""

    def __init__(self, title, items=()):
        super().__init__("\n".join([f"没有出图：{title}", *(f"- {x}" for x in items)]))


def split_tag(name):
    """PPL(Paper Plane) → (PPL, Paper Plane)：括号里的排成小字。"""
    m = BRACKET.match(name)
    return (m[1], m[2]) if m else (name, "")


def read_csv(path, need, ask):
    if not path.is_file():
        raise Stop(f"缺 {path.name}", [ask])
    raw = path.read_bytes()
    try:
        text = raw.decode("utf-8-sig")
    except UnicodeDecodeError:
        text = raw.decode("gb18030")  # Excel 另存的
    rows = list(csv.DictReader(text.splitlines()))
    lost = [c for c in need if not rows or c not in rows[0]]
    if lost:
        raise Stop(f"{path.name} 里没有这些列：{'、'.join(lost)}", [ask])
    return rows


def number(row, col, path, kind=int):
    try:
        return kind(row[col])
    except (TypeError, ValueError):
        raise Stop(f"{path} 里 {row.get('Team Name') or row.get('选手')} 的「{col}」不是数字：{row[col]!r}") from None


def load_config(folder):
    path = folder / "比赛.json"
    if not path.is_file():
        raise Stop("缺 比赛.json", ["照 example/示例赛1/比赛.json 写一份，里面每一项都要问制图人"])
    try:
        cfg = json.loads(path.read_text(encoding="utf-8-sig"))
    except json.JSONDecodeError as e:
        raise Stop(f"比赛.json 的格式不对：{e}") from None
    if not isinstance(cfg.get("赛事"), str) or not cfg["赛事"].strip() or not isinstance(cfg.get("届"), int):
        raise Stop("比赛.json 里要有「赛事」和「届」", ['问制图人：这是什么赛事、第几届？写成 "赛事": "训练赛", "届": 1'])
    return cfg


# ---------------- 赛果 ----------------
def load_results(folder, cfg):
    """返回 (队伍，按名次排好；选手；要告诉制图人的话)。"""
    teams_csv = read_csv(folder / "队伍.csv", TEAM_COLS, "问制图人要队伍数据：Overstat 后台 Organizer → Matches → 这场比赛，Overall 旁边的 Export CSV，选 Team，所有列都勾上")
    players_csv = read_csv(folder / "选手.csv", PLAYER_COLS, "问制图人要选手个人数据：同一个地方的 Export CSV，选 Player，所有列都勾上")
    errors, notes, teams, players = [], [], [], []
    for r in teams_csv:
        places = [int(x) for x in r["placementArray"].split(",") if x.strip()]
        teams.append({"key": r["Team Name"], "name": r["Team Name"], "score": number(r, "Score", "队伍.csv"), "kills": number(r, "Kills", "队伍.csv"),
                      "places": places, "place": sum(places) / len(places) if places else LOBBY})
    for r in players_csv:
        p = {"id": r["Player Id"].strip(), "name": r["Player Name"], "team": r["Team Name"], "key": r["Team Name"], "score": number(r, "Score", "选手.csv"),
             "legends": [x.strip() for x in r["Legends"].split(",") if x.strip()]}
        p.update({key: number(r, col, "选手.csv") for col, key in NUM.items()})
        players.append(p)

    played = max(len(t["places"]) for t in teams)
    if not isinstance(cfg.get("局数"), int):
        errors.append('比赛.json 里没有「局数」。问制图人：这场一共打了几局、是不是都打完了？写成 "局数": 6')
    elif cfg["局数"] != played:
        errors.append(f"制图人说打了 {cfg['局数']} 局，CSV 里是 {played} 局。多半是没打完就导出了：等全部打完再导出一次")
    if len(teams) > LOBBY:
        errors.append(f"有 {len(teams)} 队，一张图最多 {LOBBY} 队")
    if any(a["score"] < b["score"] for a, b in zip(teams, teams[1:])):
        errors.append("队伍.csv 不是按总分从高到低排的。用 Overstat 导出的原文件，不要重新排序")
    known = {t["key"] for t in teams}
    errors += [f"选手.csv 里的战队「{k}」不在 队伍.csv 里：两份 CSV 是不是同一场？" for k in sorted({p["key"] for p in players} - known)]
    errors += [f"不认识的传奇「{k}」：新传奇要先在 assets/legends.json 和 assets/legends/ 里加上" for k in sorted({k for p in players for k in p["legends"]} - set(LEGENDS))]
    for t in teams:
        mine = [p for p in players if p["key"] == t["key"]]
        total = sum(p["kills"] for p in mine)
        if total != t["kills"]:
            errors.append(f"{t['key']}：队伍击杀 {t['kills']}，队员加起来 {total}。两份 CSV 是不是同一次导出的？")
        points = sum(PLACE_POINTS[x - 1] for x in t["places"]) + t["kills"]
        if points != t["score"]:
            notes.append(f"{t['key']} 的总分是 {t['score']}，按名次分加击杀算是 {points}：有罚分或用了别的计分规则？图上照 CSV 写")
        subs = [p["name"] for p in mine if p["score"] < t["score"]]
        if subs:
            notes.append(f"{t['key']} 有 {len(mine)} 个人上过场，{'、'.join(subs)} 没打满。汇总 CSV 看不出谁打了哪几局，ELO 按打满算")
    rename = cfg.get("改名") or {}
    errors += [f"比赛.json「改名」里的「{k}」在 队伍.csv 里找不到" for k in sorted(set(rename) - known)]
    if errors:
        raise Stop("数据对不上，下面这些要问制图人", errors)
    for t in teams:
        t["name"] = rename.get(t["key"], t["key"])
    for p in players:
        p["team"] = rename.get(p["key"], p["key"])
    for i, t in enumerate(teams):
        t["rank"] = i + 1
    return teams, players, notes


def find_mvp(players, cfg):
    name = cfg.get("MVP")
    if not name:
        raise Stop("比赛.json 里没有「MVP」", ["问制图人：导播选的 MVP 是谁？写他在游戏里的名字。不要自己按数据挑"])
    found = [p for p in players if p["name"] == name]
    if len(found) != 1:
        near = [p["name"] for p in players if name.lower() in p["name"].lower() or p["name"].lower() in name.lower()]
        raise Stop(f"选手.csv 里叫「{name}」的有 {len(found)} 个", [f"名字要和 选手.csv 里一模一样{'，是不是：' + '、'.join(near) if near else ''}"])
    return found[0]


def find_champions(teams, players, cfg):
    mine = [p for p in players if p["key"] == teams[0]["key"]]
    if len(mine) == PLAYERS:
        return mine
    names = cfg.get("冠军上场") or []
    picked = [p for n in names for p in mine if p["name"] == n]
    if len(picked) != PLAYERS:
        raise Stop(f"冠军 {teams[0]['name']} 有 {len(mine)} 个人上过场：{'、'.join(p['name'] for p in mine)}",
                   [f'问制图人冠军图放哪 {PLAYERS} 个，写成 "冠军上场": ["名字1", "名字2", "名字3"]'])
    return picked


# ---------------- ELO ----------------
def load_ratings(folder, cfg):
    """返回 (赛前 ELO 名册, 这份分数是哪一场之后的)。"""
    path = folder / "赛前ELO.csv"
    if not path.is_file():
        if cfg.get("全员2400") is True:
            return [], ""
        raise Stop("没有赛前 ELO", ["问制图人要选手的赛前 ELO 积分：上一场出图时生成的 ELO_赛后.csv 就是，改名叫 赛前ELO.csv 放进来",
                               '制图人明确说「这是第一场，全员从 2400 开始」时，才在 比赛.json 里写 "全员2400": true'])
    if cfg.get("全员2400"):
        raise Stop("既有 赛前ELO.csv，又写了「全员2400」", ["问制图人用哪一个，另一个去掉"])
    out, after = [], ""
    for r in read_csv(path, ["选手", "分数"], "至少要有「选手」「分数」两列；最好直接用上一场的 ELO_赛后.csv"):
        after = r.get("截至") or after
        now = number(r, "分数", path.name, float)
        out.append({"id": (r.get("选手编号") or "").strip(), "name": r["选手"], "team": r.get("战队") or "", "now": now,
                    "games": int(r.get("累计局数") or 0), "best": float(r.get("最高分") or now)})
    for key in ("id", "name"):
        seen = [x[key] for x in out if x[key] and (key == "id" or not x["id"])]
        if len(seen) != len(set(seen)):
            raise Stop("赛前ELO.csv 里有重复的选手", sorted({x for x in seen if seen.count(x) > 1}))
    if after == f"{cfg['赛事']}{cfg['届']}":
        raise Stop(f"赛前ELO.csv 是「{after}」自己打完之后的分数，再算一次会重复加分", ["问制图人要上一场的 ELO_赛后.csv"])
    return out, after


def rate(teams, players, book, after, event):
    """算这一场的 ELO。返回 (上过场的选手，按赛后分数排好；完整的赛后名册；要告诉制图人的话)。"""
    sys.path.insert(0, str(MODEL))
    import elo_model
    by_id, by_name = {x["id"]: x for x in book if x["id"]}, {x["name"]: x for x in book if not x["id"]}
    team, rows, new, used = {t["key"]: t for t in teams}, [], [], set()
    for p in players:
        old = by_id.get(p["id"]) or by_name.get(p["name"])
        if old:
            used.add(id(old))
        else:
            new.append(p["name"])
        t = team[p["key"]]
        rows.append({**{k: p[k] for k in ("id", "name", "team", *NUM.values())}, "dmg_diff": None, "avg_place": t["place"], "lobby_games": len(t["places"]),
                     "rating": old["now"] if old else START, "games": old["games"] if old else 0, "best": old["best"] if old else START,
                     "ever_top": bool(old and old["games"] and old["best"] >= START)})
    out = elo_model.rate_lobby(rows, n_teams=LOBBY)
    for r in out:
        r["now"] = round(r["rating"] + r["dR"], 2)
        r["total_games"] = r["games"] + r["lobby_games"]
        r["best"] = max(r["best"], r["now"])
    out.sort(key=lambda r: (-r["now"], r["name"]))
    ledger = [[r["id"], r["name"], r["team"], f"{r['rating']:.2f}", f"{r['dR']:+.2f}", f"{r['now']:.2f}", r["total_games"], f"{r['best']:.2f}", event] for r in out]
    ledger += [[x["id"], x["name"], x["team"], f"{x['now']:.2f}", "", f"{x['now']:.2f}", x["games"], f"{x['best']:.2f}", event] for x in book if id(x) not in used]
    ledger.sort(key=lambda r: (-float(r[5]), r[1]))
    notes = [f"赛前 ELO 用的是「{after}」打完之后的分数，请制图人确认这就是上一场" if after else "赛前 ELO 看不出是哪一场之后的分数，请制图人确认是最新的"] if book else []
    notes += [f"赛前 ELO 里没有这 {len(new)} 个人，按新选手 2400 算。请制图人看看有没有换了账号的：{'、'.join(new)}"] if book and new else []
    return out, ledger, notes


def write_ledger(path, ledger):
    with path.open("w", encoding="utf-8-sig", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["选手编号", "选手", "战队", "赛前分数", "变动", "分数", "累计局数", "最高分", "截至"])
        w.writerows(ledger)


# ---------------- 参赛名单 ----------------
def load_roster(folder):
    path = folder / "名单.txt"
    if not path.is_file():
        raise Stop("缺 名单.txt", ["问制图人要参赛名单：从在线表格里复制粘贴，一行一队，列是 序号、战队名、队员1、队员2、队员3"])
    teams, notes, errors = [], [], []
    for i, line in enumerate(x for x in path.read_text(encoding="utf-8-sig").splitlines() if x.strip()):
        row = [c.strip() for c in line.split("\t")]
        if not row[0].isdigit():
            if i or "队名" not in line:
                errors.append(f"这一行没有序号，或者列之间不是 Tab：{line}")
            continue
        name, members = row[1] if len(row) > 1 else "", [c for c in row[2:] if c]
        if not name or not members:
            errors.append(f"第 {row[0]} 队没有队名或队员")
        elif len(members) != PLAYERS:
            notes.append(f"第 {row[0]} 队 {name} 有 {len(members)} 个人，不是 {PLAYERS} 个")
        teams.append({"no": int(row[0]), "name": name, "players": members})
    for label, values in (("序号", [t["no"] for t in teams]), ("队名", [t["name"].lower() for t in teams])):
        errors += [f"{label}重复：{v}" for v in sorted({v for v in values if values.count(v) > 1})]
    if not 1 <= len(teams) <= LOBBY:
        errors.append(f"有 {len(teams)} 队，要在 1 到 {LOBBY} 队之间")
    if errors:
        raise Stop("名单有问题，问制图人", errors)
    return sorted(teams, key=lambda t: t["no"]), notes
