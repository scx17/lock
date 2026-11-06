"""使用临时密钥验证版本发布、真实下载与离线保留，不安装服务或运行更新包。"""

import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import time
import urllib.request
import zipfile

from playwright.sync_api import expect, sync_playwright
from smoke_support import prepare_test_programs


ROOT = Path(__file__).resolve().parents[1]
_spec = importlib.util.spec_from_file_location("smoke_offline", Path(__file__).with_name("smoke-offline.py"))
_offline = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_offline)


def fixture_package(filename):
    """只创建不可执行的程序夹具，包含超过原请求限制的随机数据。"""
    with zipfile.ZipFile(filename, "w", zipfile.ZIP_DEFLATED) as archive:
        for name in ("Service/SafeExamBrowser.Service.exe", "Runtime/SafeExamBrowser.exe", "Agent/QuizLock.Agent.exe", "Engine/quizlock-client.exe", "install-client.ps1", "configure-client.ps1", "uninstall-client.ps1"):
            archive.writestr("QuizLock/" + name, "不可执行的版本更新测试夹具")
        archive.writestr("QuizLock/version.json", json.dumps({"version": "0.7.0", "platform": "windows-amd64", "packageFormat": 1}))
        archive.writestr("QuizLock/Engine/fixture.bin", secrets.token_bytes(3 * 1024 * 1024))


def wait_state(worker, expected):
    for _ in range(200):
        state = worker.call("status")["status"]
        if state["update"]["state"] == expected:
            return state
        time.sleep(0.1)
    raise AssertionError((expected, state))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--package", type=Path)
    args = parser.parse_args()
    output = ROOT / "output/client-updates"
    output.mkdir(parents=True, exist_ok=True)
    runtime = ROOT / "runtime/update-smoke"
    runtime.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="state-", dir=runtime) as temporary:
        directory = Path(temporary)
        assert directory.resolve().is_relative_to(runtime.resolve())
        server_binary, engine_binary, private = prepare_test_programs(directory, client=True)
        package = args.package.resolve() if args.package else directory / "update.zip"
        if not args.package:
            fixture_package(package)
        with zipfile.ZipFile(package) as archive:
            version = json.loads(archive.read("QuizLock/version.json"))["version"]
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        address = f"http://127.0.0.1:{port}"
        log = (output / "server.log").open("wb")
        process = subprocess.Popen([str(server_binary), "--listen", f"127.0.0.1:{port}", "--data-dir", str(directory / "server"), "--license-private-key-file", str(private), "--import-enabled=false"], stdout=log, stderr=log, creationflags=subprocess.CREATE_NO_WINDOW)
        worker = None
        try:
            for _ in range(100):
                try:
                    with urllib.request.urlopen(address + "/healthz", timeout=1) as response:
                        assert json.load(response)["status"] == "ok"
                    break
                except OSError:
                    assert process.poll() is None, "临时服务启动失败"
                    time.sleep(0.1)
            else:
                raise RuntimeError("临时服务没有就绪")
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch(channel="msedge", headless=True)
                page = browser.new_page(viewport={"width": 1440, "height": 1000})
                errors = []
                page.on("pageerror", lambda error: errors.append(str(error)))
                page.goto(address + "/setup")
                admin_password = secrets.token_urlsafe(20)
                page.locator('input[name="username"]').fill("update-parent")
                page.locator('input[name="password"]').fill(admin_password)
                page.locator('input[name="confirm"]').fill(admin_password)
                page.get_by_role("button", name="创建账号").click()
                page.wait_for_url("**/login")
                page.locator('input[name="username"]').fill("update-parent")
                page.locator('input[name="password"]').fill(admin_password)
                page.get_by_role("button", name="进入管理台").click()
                page.wait_for_url(address + "/")
                page.get_by_role("link", name="客户端版本").click()
                assert page.request.post(address + "/api/admin/client-updates", data={}).status == 403
                anonymous = browser.new_context()
                anonymous_page = anonymous.new_page()
                anonymous_page.goto(address + "/login")
                token = anonymous_page.locator('input[name="gorilla.csrf.Token"]').input_value()
                assert anonymous.request.post(address + "/api/admin/client-updates", headers={"X-CSRF-Token": token}).status == 401
                assert anonymous.request.get(address + "/api/device/client-update").status == 401
                anonymous.close()
                broken = directory / "broken.zip"
                broken.write_bytes(b"invalid zip")
                page.locator('input[name="version"]').fill(version)
                page.locator('input[name="package"]').set_input_files(broken)
                page.get_by_role("button", name="上传并发布").click()
                expect(page.locator("#client-update-upload-status")).to_contain_text("不是有效的 ZIP", timeout=10000)
                page.locator('input[name="package"]').set_input_files(package)
                page.locator('textarea[name="notes"]').fill("测试更新：保留题库与授权\n<script>不执行</script>")
                with page.expect_response(lambda response: response.url == address + "/api/admin/client-updates" and response.request.method == "POST", timeout=180000) as uploaded:
                    page.get_by_role("button", name="上传并发布").click()
                assert uploaded.value.status == 200, uploaded.value.text()
                expect(page.get_by_role("heading", name=version, exact=True)).to_be_visible(timeout=10000)
                expect(page.get_by_text("正在发布", exact=True)).to_be_visible()
                assert page.locator(".update-notes").inner_text().endswith("<script>不执行</script>")
                page.screenshot(path=str(output / "releases-desktop.png"), full_page=True)
                page.set_viewport_size({"width": 390, "height": 844})
                assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth"), "版本页窄屏溢出"
                page.screenshot(path=str(output / "releases-mobile.png"), full_page=True)
                page.set_viewport_size({"width": 1440, "height": 1000})
                page.goto(address + "/devices")
                page.locator('input[name="name"]').fill("版本更新测试电脑")
                page.get_by_role("button", name="生成一次性登记凭据").click()
                registration = page.locator(".transfer-code").inner_text().strip()
                client_data = directory / "client"
                _offline.configure(engine_binary, client_data, serverUrl=address, registrationCode=registration)
                worker = _offline.Worker(engine_binary, client_data)
                for _ in range(100):
                    current = worker.call("status")["status"]
                    if current["connected"]:
                        break
                    time.sleep(0.1)
                else:
                    raise AssertionError(current)
                worker.call("checkUpdate")
                available = wait_state(worker, "available")
                assert not available["license"]["authorized"], "测试必须覆盖未授权客户端"
                release_id = available["update"]["release"]["id"]
                worker.call("requestUpdate", expect_ok=False, password="wrong", releaseId=release_id)
                worker.call("requestUpdate", password=_offline.PASSWORD, releaseId=release_id)
                ready = wait_state(worker, "ready")
                downloaded = client_data / "updates/package.zip"
                assert hashlib.sha256(downloaded.read_bytes()).hexdigest() == hashlib.sha256(package.read_bytes()).hexdigest()
                assert ready["mode"] == available["mode"] and ready["cycleId"] == available["cycleId"]
                for _ in range(100):
                    devices = page.request.get(address + "/api/admin/devices").json()
                    info = devices[0].get("client", {})
                    if info.get("update", {}).get("state") == "ready":
                        break
                    time.sleep(0.1)
                else:
                    raise AssertionError(devices)
                assert info["version"] == "0.6.0-test"
                page.reload()
                expect(page.locator("[data-device-version]")).to_contain_text("等待桌面恢复")
                page.screenshot(path=str(output / "device-update-desktop.png"), full_page=True)
                page.set_viewport_size({"width": 390, "height": 844})
                assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth"), "设备页窄屏溢出"
                page.screenshot(path=str(output / "device-update-mobile.png"), full_page=True)
                page.goto(address + "/client-updates")
                page.get_by_role("button", name="撤回此版本").click()
                worker.call("checkUpdate")
                wait_state(worker, "idle")
                process.terminate()
                process.wait(timeout=15)
                worker.call("checkUpdate")
                time.sleep(0.5)
                offline = worker.call("status")["status"]
                assert offline["update"]["currentVersion"] == "0.6.0-test" and offline["cycleId"] == available["cycleId"]
                assert downloaded.exists()
                assert not errors, errors
                browser.close()
                result = {"version": version, "package_bytes": package.stat().st_size, "admin_auth_csrf": "passed", "invalid_zip": "rejected", "unlicensed_password_download": "passed", "sha256": "matched", "backend_status": "ready", "withdraw": "passed", "offline_current_version": "preserved", "page_errors": errors, "mobile_overflow": False, "real_service_install": "not_run"}
                (output / "smoke-result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
                print(json.dumps(result, ensure_ascii=False), flush=True)
        finally:
            if worker is not None:
                worker.close()
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=15)
            log.close()


if __name__ == "__main__":
    main()
