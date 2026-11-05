"""在独立临时数据目录验证后台页面、登录和响应式布局。"""

from __future__ import annotations

import argparse
import json
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
import time
import urllib.request

from playwright.sync_api import sync_playwright


ROOT = Path(__file__).resolve().parents[1]


def main() -> None:
    sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=ROOT / "output/server/windows-amd64/quizlock-server.exe")
    parser.add_argument("--port", type=int, default=18765)
    arguments = parser.parse_args()
    binary = arguments.binary.resolve()
    output = ROOT / "output" / "smoke-web"
    output.mkdir(parents=True, exist_ok=True)
    runtime = (ROOT / "runtime" / "browser-smoke").resolve()
    runtime.mkdir(parents=True, exist_ok=True)
    address = f"http://127.0.0.1:{arguments.port}"
    with tempfile.TemporaryDirectory(prefix="state-", dir=runtime) as directory:
        assert Path(directory).resolve().is_relative_to(runtime)
        subprocess.run([str(binary), "import-batch", "--batch", str(ROOT / "data/question-bank/2026-11-04-batch01"), "--data-dir", directory], check=True, capture_output=True)
        with (output / "server.log").open("wb") as log:
            process = subprocess.Popen([str(binary), "--listen", f"127.0.0.1:{arguments.port}", "--data-dir", directory, "--import-enabled=false"], stdout=log, stderr=log, creationflags=subprocess.CREATE_NO_WINDOW if sys.platform == "win32" else 0)
            try:
                for _ in range(50):
                    try:
                        with urllib.request.urlopen(address + "/healthz", timeout=1) as response:
                            assert json.load(response)["status"] == "ok"
                        break
                    except OSError:
                        if process.poll() is not None:
                            raise RuntimeError("测试服务器退出，请查看 output/smoke-web/server.log")
                        time.sleep(0.1)
                else:
                    raise RuntimeError("测试服务器未就绪")
                with sync_playwright() as playwright:
                    browser = playwright.chromium.launch(channel="msedge", headless=True)
                    page = browser.new_page(viewport={"width": 1440, "height": 1000}, device_scale_factor=1)
                    errors = []
                    page.on("pageerror", lambda error: errors.append(str(error)))
                    page.goto(address + "/setup")
                    password = secrets.token_urlsafe(20)
                    page.locator('input[name="username"]').fill("smoke-parent")
                    page.locator('input[name="password"]').fill(password)
                    page.locator('input[name="confirm"]').fill(password)
                    page.screenshot(path=str(output / "setup-desktop.png"))
                    page.get_by_role("button", name="创建账号").click()
                    try:
                        page.wait_for_url("**/login", timeout=8000)
                    except Exception:
                        page.screenshot(path=str(output / "setup-after-submit.png"))
                        print(json.dumps({"setup_failure_url": page.url, "page_text": page.locator("body").inner_text()[:2000]}, ensure_ascii=False), flush=True)
                        browser.close()
                        raise
                    page.locator('input[name="username"]').fill("smoke-parent")
                    page.locator('input[name="password"]').fill(password)
                    page.get_by_role("button", name="进入管理台").click()
                    page.wait_for_url(address + "/")
                    starter_count = len(json.loads((ROOT / "server/internal/starter/questions.json").read_text(encoding="utf-8")))
                    assert str(199 + starter_count) in page.locator("main").inner_text()
                    page.screenshot(path=str(output / "dashboard-desktop.png"))
                    page.locator('nav a[href="/questions"]').click()
                    assert page.locator("tbody tr").count() == 30
                    page.screenshot(path=str(output / "questions-desktop.png"))
                    page.locator('a[href^="/sources/"]').first.click()
                    assert page.locator('textarea[name="prompt"]').input_value()
                    page.screenshot(path=str(output / "editor-desktop.png"))
                    page.locator('nav a[href="/catalog"]').click()
                    assert page.locator('input[name="baseline"]').input_value() == "10"
                    page.screenshot(path=str(output / "catalog-desktop.png"))
                    page.locator('nav a[href="/imports"]').click()
                    assert page.locator('input[name="schedule"]').input_value() == "06:00"
                    page.screenshot(path=str(output / "imports-desktop.png"))
                    page.get_by_role("button", name="保存采集设置").click()
                    assert "采集设置已保存" in page.locator("main").inner_text()
                    page.set_viewport_size({"width": 390, "height": 844})
                    page.screenshot(path=str(output / "imports-mobile.png"))
                    assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth"), "采集页窄屏产生页面级横向溢出"
                    page.set_viewport_size({"width": 390, "height": 844})
                    page.goto(address + "/")
                    page.screenshot(path=str(output / "dashboard-mobile.png"))
                    assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth"), "窄屏产生页面级横向溢出"
                    page.get_by_role("button", name="退出管理台").click()
                    page.wait_for_url("**/login")
                    assert not errors, errors
                    browser.close()
                print(json.dumps({"browser": "Microsoft Edge headless", "login_logout": "passed", "real_seed_sources": 199, "source_catalog_import_pages": "passed", "mobile_overflow": False, "page_errors": errors, "screenshots": str(output)}, ensure_ascii=False))
            finally:
                process.terminate()
                process.wait(timeout=10)


if __name__ == "__main__":
    main()
