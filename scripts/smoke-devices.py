"""在临时数据目录验证两台模拟设备、四类答题、提醒和错题统计。"""

from __future__ import annotations

import argparse
import hashlib
from datetime import datetime, timezone
import json
from pathlib import Path
import secrets
import sqlite3
import subprocess
import sys
import tempfile
import time
import urllib.request

from playwright.sync_api import expect, sync_playwright
from smoke_support import prepare_test_programs


ROOT = Path(__file__).resolve().parents[1]


def seed_test_questions(database: Path) -> None:
    """只向独立临时库写入明确标注的测试夹具。"""
    with sqlite3.connect(database, timeout=5) as db:
        db.execute("PRAGMA foreign_keys=ON")
        db.execute("INSERT INTO textbooks(id,grade,subject_id,semester,edition,verified) VALUES(1001,2,2,'upper','浏览器测试教材',1)")
        for index in (1, 2):
            db.execute("INSERT INTO lessons(id,textbook_id,name,position,is_course,verified) VALUES(?,1001,?,?,1,1)", (1000 + index, f"测试第 {index} 课", index))
        kinds = ("single_choice", "multiple_choice", "true_false", "short_text")
        for index in range(8):
            identifier = f"browser-fixture-{index}"
            kind = kinds[index % 4]
            options = [{"id": "A", "text": "选项 $5$"}, {"id": "B", "text": "选项二"}, {"id": "C", "text": "选项三"}]
            answer = {"choiceIds": ["A"]}
            if kind == "multiple_choice":
                answer = {"choiceIds": ["A", "C"]}
            elif kind == "true_false":
                options = [{"id": "T", "text": "正确"}, {"id": "F", "text": "错误"}]
                answer = {"choiceIds": ["T"]}
            elif kind == "short_text":
                options = []
                answer = {"blanks": [["5 cm", "5厘米"], ["ABC"]], "ignoreCase": True, "normalizeWidth": True}
            db.execute("INSERT INTO source_questions(id,primary_provider_id,subject_id,grade,source_type,prompt,options_json,answer_text,reference_text,fingerprint,structure_status,review_reasons_json,raw_json,created_at) VALUES(?,?,2,2,?,'测试来源','[]','','',?,'test','[]','{}','2026-11-05T00:00:00Z')", (1001 + index, 1001 + index, kind, identifier))
            db.execute("INSERT INTO questions(id,source_id,subject_id,kind,prompt,options_json,answer_json,fingerprint,status,active,reviewed,updated_at) VALUES(?,?,2,?,?,?,?,?,'published',1,1,'2026-11-05T00:00:00Z')", (identifier, 1001 + index, kind, f"[浏览器测试夹具 {index}] 计算 $5 \\times 2$。<script>window.fixtureInjected=true</script>", json.dumps(options, ensure_ascii=False), json.dumps(answer, ensure_ascii=False), identifier))
            db.execute("INSERT INTO question_lessons(question_id,lesson_id,verified) VALUES(?,?,1)", (identifier, 1001 + index % 2))


def main() -> None:
    sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=ROOT / "output/server/windows-amd64/quizlock-server.exe")
    parser.add_argument("--port", type=int, default=18766)
    parser.add_argument("--license-private-key", type=Path, help="测试程序对应的临时发行私钥；留空自动构建测试程序")
    args = parser.parse_args()
    output = ROOT / "output/smoke-devices"
    output.mkdir(parents=True, exist_ok=True)
    runtime = ROOT / "runtime/browser-device-smoke"
    runtime.mkdir(parents=True, exist_ok=True)
    address = f"http://127.0.0.1:{args.port}"
    with tempfile.TemporaryDirectory(prefix="state-", dir=runtime) as directory:
        binary, private = args.binary.resolve(), args.license_private_key
        if private is None:
            binary, _, private = prepare_test_programs(directory)
        with (output / "server.log").open("wb") as log:
            process = subprocess.Popen([str(binary), "--listen", f"127.0.0.1:{args.port}", "--data-dir", directory, "--license-private-key-file", str(private), "--import-enabled=false"], stdout=log, stderr=log, creationflags=subprocess.CREATE_NO_WINDOW if sys.platform == "win32" else 0)
            try:
                for _ in range(70):
                    try:
                        with urllib.request.urlopen(address + "/healthz", timeout=1) as response:
                            assert json.load(response)["status"] == "ok"
                        break
                    except OSError:
                        if process.poll() is not None:
                            raise RuntimeError("测试服务器退出，请查看 output/smoke-devices/server.log")
                        time.sleep(0.1)
                else:
                    raise RuntimeError("测试服务器未就绪")
                seed_test_questions(Path(directory) / "quizlock.sqlite3")
                with sync_playwright() as playwright:
                    browser = playwright.chromium.launch(channel="msedge", headless=True)
                    context = browser.new_context(viewport={"width": 1440, "height": 1000})
                    errors = []

                    def console_message(message):
                        if message.type != "error":
                            return
                        location = message.location.get("url", "")
                        # 浏览器自动探测的可选图标缺省不影响业务资源与脚本校验。
                        if location == address + "/favicon.ico" and "404" in message.text:
                            return
                        errors.append(f"{message.text} ({location})")

                    def observe(page):
                        page.on("pageerror", lambda error: errors.append(str(error)))
                        page.on("console", console_message)

                    context.on("page", observe)
                    page = context.new_page()
                    page.goto(address + "/setup")
                    password = secrets.token_urlsafe(20)
                    page.locator('[name="username"]').fill("smoke-parent")
                    page.locator('[name="password"]').fill(password)
                    page.locator('[name="confirm"]').fill(password)
                    page.get_by_role("button", name="创建账号").click()
                    page.wait_for_url("**/login")
                    page.locator('[name="username"]').fill("smoke-parent")
                    page.locator('[name="password"]').fill(password)
                    page.get_by_role("button", name="进入管理台").click()
                    page.wait_for_url(address + "/")
                    page.goto(address + "/devices")
                    page.get_by_label("设备名称").fill("测试电脑 A")
                    page.get_by_role("button", name="生成一次性登记凭据").click()
                    code = page.locator(".transfer-code").inner_text()
                    csrf = page.locator('[name="gorilla.csrf.Token"]').first.input_value()

                    def api(method, path, data=None, token=None):
                        headers = {"Authorization": "Bearer " + token} if token else {"X-CSRF-Token": csrf}
                        response = context.request.fetch(address + path, method=method, data=data, headers=headers)
                        assert response.ok, (path, response.status, response.text())
                        return response.json()

                    a = api("POST", "/api/device/register", {"code": code})
                    invite = api("POST", "/api/admin/devices/invitations", {"name": "测试电脑 B"})
                    b = api("POST", "/api/device/register", {"code": invite["code"]})
                    aid, bid = a["device"]["id"], b["device"]["id"]
                    inputs = {}
                    for registered in (a, b):
                        did = registered["device"]["id"]
                        inputs[did] = {"mode": "suspended", "suspensionId": registered["device"]["suspensionId"], "executedControlRevision": 0, "receivedPolicyVersion": 1, "appliedPolicyVersion": 0, "passwordReady": True, "phase": "Exempt"}
                        machine = hashlib.sha256(did.encode()).hexdigest()
                        grant = api("POST", "/api/admin/licenses", {"operationId": "grant-" + did, "machineId": machine, "term": "perpetual"})
                        inputs[did]["license"] = {"machineId": machine, "code": grant["code"]}
                        api("POST", "/api/device/sync", inputs[did], registered["token"])
                    page.goto(address + "/devices/" + aid)
                    page.locator('[data-field="lessonMode"]').select_option("range")
                    page.locator('[data-field="fromLessonId"]').select_option("1001")
                    page.locator('[data-field="toLessonId"]').select_option("1002")
                    page.get_by_role("button", name="预览题量").click()
                    assert "匹配 8 道" in page.locator("main").inner_text()
                    assert page.locator('[data-field="fromLessonId"]').input_value() == "1001"
                    page.get_by_role("button", name="增加一组选题范围").click()
                    assert page.locator(".scope").count() == 2
                    page.locator(".scope").last.get_by_role("button", name="移除此组").click()
                    page.get_by_role("button", name="保存并下发策略").click()
                    page.wait_for_url("**/devices/" + aid + "?notice=**")
                    # 保留光标，避免旧版 Playwright 为截图注入被 CSP 拒绝的内联样式。
                    page.screenshot(path=str(output / "device-policy-desktop.png"), full_page=True, caret="initial")
                    inputs[aid]["receivedPolicyVersion"] = 2
                    api("POST", "/api/device/sync", inputs[aid], a["token"])
                    page.get_by_role("button", name="重新启用定时锁屏", exact=True).click()
                    policy_b = {"intervalSeconds": 600, "policyVersion": 1, "questionScopes": [{"kinds": ["short_text"]}]}
                    api("PUT", f"/api/admin/devices/{bid}/policy", policy_b)
                    inputs[bid]["receivedPolicyVersion"] = 2
                    api("POST", "/api/device/sync", inputs[bid], b["token"])
                    api("POST", f"/api/admin/devices/{bid}/commands", {"operationId": "enable-b", "kind": "enable", "controlRevision": 0, "suspensionId": inputs[bid]["suspensionId"]})
                    for registered in (a, b):
                        did = registered["device"]["id"]
                        synced = api("POST", "/api/device/sync", inputs[did], registered["token"])
                        command = synced["command"]
                        inputs[did].update(mode="enabled", suspensionId="", executedControlRevision=command["revision"], appliedPolicyVersion=2, phase="Counting", receipts=[{"operationId": command["operationId"], "revision": command["revision"], "status": "executed"}])
                        api("POST", "/api/device/sync", inputs[did], registered["token"])
                        inputs[did]["receipts"] = []
                    play = context.new_page()
                    version = 2
                    for kind in ("single_choice", "multiple_choice", "true_false", "short_text"):
                        saved = api("PUT", f"/api/admin/devices/{aid}/policy", {"intervalSeconds": 300, "policyVersion": version, "questionScopes": [{"kinds": [kind], "textbookIds": [1001]}]})
                        version = saved["policy"]["policyVersion"]
                        inputs[aid].update(receivedPolicyVersion=version, appliedPolicyVersion=version, cycleId="browser-" + kind)
                        api("POST", "/api/device/sync", inputs[aid], a["token"])
                        session = api("POST", "/api/device/lock-sessions", {"cycleId": inputs[aid]["cycleId"], "policyVersion": version}, a["token"])
                        play.goto(address + session["playUrl"])
                        play.locator("#submit-answer").wait_for(state="visible")
                        expect(play.locator("#submit-answer")).to_be_enabled()
                        assert play.locator(".katex").count() >= 1
                        assert not play.evaluate("Boolean(window.fixtureInjected)")
                        before = play.locator("#prompt").inner_text()
                        if kind == "short_text":
                            play.locator('[name="blank"]').nth(0).fill("wrong")
                            play.locator('[name="blank"]').nth(1).fill("wrong")
                        else:
                            wrong_choice = "F" if kind == "true_false" else "B"
                            play.locator(f'[name="choice"][value="{wrong_choice}"]').check()
                        play.get_by_role("button", name="提交答案").click()
                        expect(play.locator("#status")).to_contain_text("这题还不对")
                        assert before != play.locator("#prompt").inner_text()
                        if kind == "short_text":
                            play.locator('[name="blank"]').nth(0).fill("５厘米")
                            play.locator('[name="blank"]').nth(1).fill("ａｂｃ")
                        else:
                            for choice in {"single_choice": ["A"], "multiple_choice": ["A", "C"], "true_false": ["T"]}[kind]:
                                play.locator(f'[name="choice"][value="{choice}"]').check()
                        play.screenshot(path=str(output / f"play-{kind}-desktop.png"), caret="initial")
                        play.set_viewport_size({"width": 390, "height": 844})
                        assert not play.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                        play.screenshot(path=str(output / f"play-{kind}-mobile.png"), caret="initial")
                        play.get_by_role("button", name="提交答案").click()
                        expect(play.locator("#status")).to_contain_text("本轮已通过")
                        assert api("GET", "/api/device/lock-sessions/" + session["id"], token=a["token"])["passed"]
                        api("POST", "/api/device/lock-sessions/" + session["id"] + "/complete", {"reason": "passed"}, a["token"])
                        play.set_viewport_size({"width": 1440, "height": 1000})
                    play.close()
                    page.bring_to_front()
                    command = api("POST", f"/api/admin/devices/{bid}/commands", {"operationId": "stop-b", "kind": "suspend", "controlRevision": 1})
                    inputs[bid].update(mode="suspended", suspensionId=command["suspensionId"], executedControlRevision=command["revision"], phase="Exempt", receipts=[{"operationId": command["operationId"], "revision": command["revision"], "status": "executed"}])
                    api("POST", "/api/device/sync", inputs[bid], b["token"])
                    inputs[bid]["receipts"] = []
                    page.goto(address + "/reminders")
                    page.locator(f'[name="deviceIds"][value="{aid}"]').check()
                    page.locator(f'[name="deviceIds"][value="{bid}"]').check()
                    page.get_by_label("提醒内容").fill("测试提醒：看看远处。<script>不会执行</script>")
                    page.get_by_role("button", name="保存提醒").click()
                    for registered in (a, b):
                        did = registered["device"]["id"]
                        synced = api("POST", "/api/device/sync", inputs[did], registered["token"])
                        assert len(synced["reminders"]) == 1
                        inputs[did]["reminderReceipts"] = [{"deliveryId": synced["reminders"][0]["deliveryId"], "displayedAt": datetime.now(timezone.utc).isoformat()}]
                        api("POST", "/api/device/sync", inputs[did], registered["token"])
                    page.reload()
                    assert page.locator("tbody").inner_text().count("已展示") == 2
                    page.screenshot(path=str(output / "reminders-desktop.png"), full_page=True, caret="initial")
                    page.set_viewport_size({"width": 390, "height": 844})
                    assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                    page.screenshot(path=str(output / "reminders-mobile.png"), full_page=True, caret="initial")
                    statistics = api("GET", "/api/admin/mistakes")
                    assert statistics["summary"]["attempts"] == 8
                    assert statistics["summary"]["wrongAnswers"] == 4
                    assert statistics["summary"]["wrongRate"] == 50
                    assert statistics["summary"]["wrongQuestions"] == 4
                    assert all(item["weight"] == 3 and item["deviceId"] == aid for item in statistics["items"])
                    page.set_viewport_size({"width": 1440, "height": 1000})
                    page.goto(address + "/mistakes")
                    assert page.locator("tbody tr").count() == 4
                    assert not page.evaluate("Boolean(window.fixtureInjected)")
                    page.screenshot(path=str(output / "mistakes-desktop.png"), full_page=True, caret="initial")
                    page.locator('select[name="deviceId"]').select_option(bid)
                    page.get_by_role("button", name="查看统计").click()
                    expect(page.locator(".empty")).to_contain_text("还没有错题")
                    page.screenshot(path=str(output / "mistakes-empty.png"), full_page=True, caret="initial")
                    page.set_viewport_size({"width": 390, "height": 844})
                    assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                    page.screenshot(path=str(output / "mistakes-empty-mobile.png"), full_page=True, caret="initial")
                    page.locator('select[name="deviceId"]').select_option(aid)
                    page.get_by_role("button", name="查看统计").click()
                    assert page.locator("tbody tr").count() == 4
                    page.set_viewport_size({"width": 390, "height": 844})
                    assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                    page.screenshot(path=str(output / "mistakes-mobile.png"), full_page=True, caret="initial")
                    for path, name in ((f"/devices/{aid}", "device-policy-mobile"), ("/devices", "devices-mobile")):
                        page.goto(address + path)
                        assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                        page.screenshot(path=str(output / (name + ".png")), full_page=True, caret="initial")
                    assert not errors, errors
                    browser.close()
                print(json.dumps({"two_devices": "passed", "four_quiz_kinds": "passed", "wrong_replacement": "passed", "local_katex": "passed", "reminder_display": "passed", "mistake_statistics": "passed", "device_statistics_filter": "passed", "mobile_overflow": False, "page_errors": errors, "screenshots": str(output)}, ensure_ascii=False))
            finally:
                process.terminate()
                process.wait(timeout=10)


if __name__ == "__main__":
    main()
