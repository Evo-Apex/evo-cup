"""检查这台电脑出的图和标准图是不是一样：python check.py

用 example/示例赛1 的虚构数据出五张图，和 example/示例赛1/标准图/ 逐像素比，ELO 逐个数字比。
换了系统，字的边缘会差不到 1 像素，这种不算；字体、颜色、字号、位置不对就算。

python check.py --update   版式改了（维护者同意过）以后，重新生成标准图
"""
import argparse
import sys
from pathlib import Path

from PIL import Image, ImageChops, ImageFilter

import data
import make

HERE = Path(__file__).resolve().parent
EXAMPLE = HERE / "example" / "示例赛1"
STANDARD = EXAMPLE / "标准图"
OUT = HERE / "check-output"
FAR = 48  # 一个像素的红、绿、蓝差多少算不一样（满分 255）
LIMIT = 0.1  # 一张图最多百分之几的像素不一样。实测：字体微调不同最多 0.02%，标题字号差 4 像素就有 0.4%


def outside(a, b):
    """a 里有多少像素，在 b 的同一位置和周围 1 像素里都找不到相近的颜色（黑白图，白的是找不到的）。"""
    far = Image.new("L", a.size)
    for x, y in zip(a.split(), b.split()):
        over = ImageChops.subtract(x, y.filter(ImageFilter.MaxFilter(3)))
        under = ImageChops.subtract(y.filter(ImageFilter.MinFilter(3)), x)
        far = ImageChops.lighter(far, ImageChops.lighter(over, under).point(lambda v: 255 if v > FAR else 0))
    return far


def compare(mine, standard, diff_file):
    """返回不一样的像素占百分之几，并存一张标出差别的图。"""
    a, b = Image.open(mine).convert("RGB"), Image.open(standard).convert("RGB")
    if a.size != b.size:
        return 100.0
    far = ImageChops.lighter(outside(a, b), outside(b, a))
    far.save(diff_file)
    return far.histogram()[255] * 100 / (a.size[0] * a.size[1])


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--update", action="store_true", help="重新生成标准图")
    out = STANDARD if ap.parse_args().update else OUT
    files = [f for roster in (False, True) for f in make.make(EXAMPLE, out, roster, scales=(1,))[0]]
    if out == STANDARD:
        print(f"标准图更新了：{STANDARD}")
        return
    bad = []
    for f in files:
        want = STANDARD / f.name
        if f.suffix == ".csv":
            ok, text = f.read_text(encoding="utf-8-sig") == want.read_text(encoding="utf-8-sig"), "数字"
        else:
            share = compare(f, want, OUT / f"差别_{f.name}")
            ok, text = share <= LIMIT, f"{share:.3f}% 的像素不一样"
        print(("一样  " if ok else "不一样"), f.name, text)
        bad += [] if ok else [f.name]
    if bad:
        raise data.Stop("这台电脑出的图和标准图不一样，先别给制图人出图",
                        [f"看 {OUT} 里「差别_」开头的图，白的地方就是不一样的", "确认 requirements.txt 里的版本装对了，pages.py、assets/ 没有改过"])
    print("都一样，可以出图了。")


if __name__ == "__main__":
    for s in (sys.stdout, sys.stderr):
        s.reconfigure(encoding="utf-8")
    main()
