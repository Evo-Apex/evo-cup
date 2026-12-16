"""网页 → PNG。用 requirements.txt 里锁定版本的 Playwright 自带的 Chromium：换浏览器、换版本，字的粗细和位置会变。"""
import json
import tempfile
from contextlib import contextmanager
from pathlib import Path

from playwright.sync_api import Error, sync_playwright

import data

SIZE = {"width": 1920, "height": 1080}
ARGS = ["--font-render-hinting=none", "--disable-lcd-text", "--force-color-profile=srgb"]


@contextmanager
def browser():
    with sync_playwright() as p:
        try:
            b = p.chromium.launch(args=ARGS)
        except Error as e:
            if "Executable doesn't exist" in str(e):
                raise data.Stop("还没装浏览器", ["运行：python -m playwright install chromium"]) from None
            raise
        try:
            yield b
        finally:
            b.close()


def shoot(b, page_html, outputs):
    """outputs：{放大倍数: 文件}。有字放不下就停下；返回缩小过的字。"""
    with tempfile.TemporaryDirectory(prefix="evocup_") as tmp:
        src = Path(tmp) / "page.html"
        src.write_text(page_html, encoding="utf-8")
        small = []
        for scale, out in outputs.items():
            page = b.new_page(viewport=SIZE, device_scale_factor=scale)
            page.goto(src.as_uri())
            page.wait_for_function("document.body.dataset.report")
            report = json.loads(page.evaluate("document.body.dataset.report"))
            broken = page.evaluate("[...document.fonts].filter(f=>f.status==='error').map(f=>f.family)")
            if broken:
                raise data.Stop("字体没有加载", [f"assets/fonts/ 里的文件不全：{'、'.join(broken)}"])
            if report["over"]:
                raise data.Stop(f"{out.name} 有字放不下", [f"{x}：问制图人能不能用简称（队名写进 比赛.json 的「改名」）" for x in report["over"]])
            small = report["small"]
            page.screenshot(path=str(out))
            page.close()
    return small
