"""Evo Cup 横图。步骤和要问制图人的话都在 AGENTS.md。

python make.py matches/训练赛2            赛果四张：积分榜、选手ELO、MVP、冠军，外加 ELO_赛后.csv
python make.py matches/训练赛2 --roster   赛前一张：参赛名单
每张出两份：1920×1080 和 4K，放在那个文件夹的 出图/ 里。
"""
import argparse
import sys
from pathlib import Path

import data
import pages
import render


def build(folder, roster=False):
    """返回 ({图名: 网页}, 赛后名册, 要告诉制图人的话)。"""
    cfg = data.load_config(folder)
    if roster:
        teams, notes = data.load_roster(folder)
        return {"参赛名单": pages.roster(cfg, teams)}, None, notes
    teams, players, notes = data.load_results(folder, cfg)
    me, three = data.find_mvp(players, cfg), data.find_champions(teams, players, cfg)
    rated, ledger, more = data.rate(players, *data.load_ratings(folder, cfg), f"{cfg['赛事']}{cfg['届']}", data.load_weight(cfg))
    notes += more
    face = next((f for f in (folder / f"MVP头像.{ext}" for ext in ("png", "jpg", "jpeg", "webp")) if f.is_file()), None)
    if not face:
        notes.append("没有 MVP头像，图上放的是传奇图标。问制图人有没有这位选手在 Evo Cup 官网的头像")
    return {"积分榜": pages.board(cfg, teams), "选手ELO": pages.elo(cfg, rated), "MVP": pages.mvp(cfg, players, me, face),
            "冠军": pages.champion(cfg, teams[0], three)}, ledger, notes


def make(folder, out, roster=False, scales=(1, 2)):
    """出图到 out，返回 (出好的文件, 要告诉制图人的话)。"""
    cfg = data.load_config(folder)
    html, ledger, notes = build(folder, roster)
    out.mkdir(parents=True, exist_ok=True)
    files = []
    with render.browser() as b:
        for kind, page in html.items():
            targets = {s: out / f"EvoCup_{cfg['赛事']}{cfg['届']}_{kind}{'_4K' if s == 2 else ''}.png" for s in scales}
            notes += [f"{kind}字缩小了：{x}" for x in render.shoot(b, page, targets)]
            files += targets.values()
    if ledger:
        files.append(out / "ELO_赛后.csv")
        data.write_ledger(files[-1], ledger)
    return files, notes


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("folder", type=Path, help="这场比赛的文件夹")
    ap.add_argument("--roster", action="store_true", help="出赛前的参赛名单")
    args = ap.parse_args()
    folder = args.folder.resolve()
    if not folder.is_dir():
        raise data.Stop(f"没有这个文件夹：{folder}")
    files, notes = make(folder, folder / "出图", args.roster)
    print("出好了：")
    for f in files:
        print("-", f)
    for n in dict.fromkeys(notes):
        print("留意：" + n)


if __name__ == "__main__":
    for s in (sys.stdout, sys.stderr):
        s.reconfigure(encoding="utf-8")
    main()
