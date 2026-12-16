"""验证临时发行密钥、后台四档授权、离线答题、无题锁屏、本机设置和远程解锁，不启动SEB。"""

import argparse
import importlib.util
from contextlib import closing
import json
from pathlib import Path
import secrets
import sqlite3
import subprocess
import tempfile
import time
import urllib.request

from playwright.sync_api import expect, sync_playwright
from smoke_support import prepare_test_programs

_fixture_spec = importlib.util.spec_from_file_location("smoke_devices", Path(__file__).with_name("smoke-devices.py"))
_fixture_module = importlib.util.module_from_spec(_fixture_spec)
_fixture_spec.loader.exec_module(_fixture_module)
seed_test_questions = _fixture_module.seed_test_questions

ROOT = Path(__file__).resolve().parents[1]
PASSWORD = "offline-smoke-only-password-4421"


class Worker:
    def __init__(self, binary, directory):
        self.process = subprocess.Popen([str(binary), "--data-dir", str(directory)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, encoding="utf-8", creationflags=subprocess.CREATE_NO_WINDOW)

    def call(self, op, expect_ok=True, **kwargs):
        self.process.stdin.write(json.dumps({"op": op, **kwargs}, ensure_ascii=False) + "\n")
        self.process.stdin.flush()
        line = self.process.stdout.readline()
        assert line, "本地引擎未返回响应"
        response = json.loads(line)
        assert response["ok"] == expect_ok, response
        return response

    def ready(self, phase):
        for _ in range(100):
            state = self.call("status")["status"]
            if state["phase"] == phase:
                return state
            time.sleep(0.1)
        raise AssertionError((phase, state))

    def close(self):
        if self.process.poll() is None:
            self.process.stdin.close()
            self.process.wait(timeout=20)
        assert self.process.returncode == 0, self.process.stderr.read()
        self.process.stdout.close()
        self.process.stderr.close()


def configure(binary, directory, **values):
    result = subprocess.run([str(binary), "configure", "--data-dir", str(directory)], input=json.dumps({"password": PASSWORD, **values}), text=True, encoding="utf-8", capture_output=True)
    assert result.returncode == 0, result.stderr


def change_state(directory, callback):
    with closing(sqlite3.connect(directory / "client.sqlite3")) as database, database:
        state = json.loads(database.execute("SELECT json FROM state WHERE id=1").fetchone()[0])
        callback(state, database)
        database.execute("UPDATE state SET json=? WHERE id=1", (json.dumps(state),))


def prepare_due(directory, kind=None):
    def update(state, database):
        state.update(phase="StartingQuiz", elapsed=state["policy"]["intervalSeconds"] * 1_000_000_000)
        if kind is not None:
            pool = json.loads(database.execute("SELECT pool FROM cycles WHERE id=?", (state["cycleId"],)).fetchone()[0])
            state.update(index=next(i for i, item in enumerate(pool) if item["question"]["kind"] == kind), assignmentId=secrets.token_hex(16))
    change_state(directory, update)


def next_cycle(directory, remove_license=False):
    def update(state, database):
        state.update(phase="NotReady", cycleId="", token="", assignmentId="", elapsed=0, index=-1)
        if remove_license:
            state["licenseCode"] = ""
    change_state(directory, update)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path)
    parser.add_argument("--server", type=Path)
    parser.add_argument("--license-private-key", type=Path)
    args = parser.parse_args()
    output = ROOT / "output/smoke-offline"
    output.mkdir(parents=True, exist_ok=True)
    runtime = ROOT / "runtime/offline-smoke"
    runtime.mkdir(parents=True, exist_ok=True)
    answers = {item["id"]: item["answer"] for item in json.loads((ROOT / "server/internal/starter/questions.json").read_text(encoding="utf-8"))}
    with tempfile.TemporaryDirectory(prefix="state-", dir=runtime) as name:
        directory = Path(name).resolve()
        assert directory.is_relative_to(runtime.resolve())
        if args.license_private_key is None:
            server_binary, binary, private = prepare_test_programs(directory, client=True)
        else:
            binary, server_binary, private = args.binary.resolve(), args.server.resolve(), args.license_private_key.resolve()
        trial = directory / "trial-client"
        client = directory / "client"
        configure(binary, trial)
        worker = None
        server = None
        log = (output / "server.log").open("wb")
        address = "http://127.0.0.1:18772"

        def start_server():
            process = subprocess.Popen([str(server_binary), "--listen", "127.0.0.1:18772", "--data-dir", str(directory / "server"), "--license-private-key-file", str(private), "--import-enabled=false"], stdout=log, stderr=log, creationflags=subprocess.CREATE_NO_WINDOW)
            for _ in range(80):
                try:
                    with urllib.request.urlopen(address + "/healthz", timeout=1) as response:
                        assert response.status == 200
                    return process
                except OSError:
                    if process.poll() is not None:
                        raise AssertionError("测试服务器启动失败")
                    time.sleep(0.1)
            process.terminate()
            raise AssertionError("测试服务器未就绪")

        try:
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch(channel="msedge", headless=True)
                context = browser.new_context(viewport={"width": 1440, "height": 1000})
                errors = []
                context.on("page", lambda page: page.on("pageerror", lambda error: errors.append(str(error))))
                page = context.new_page()

                worker = Worker(binary, trial)
                initial = worker.ready("Counting")
                assert initial["intervalSeconds"] == 300 and initial["lockOnly"] and not initial["connected"]
                machine = initial["license"]["machineId"]
                worker.close()
                prepare_due(trial)
                worker = Worker(binary, trial)
                locked = worker.ready("StartingQuiz")
                worker.call("started", cycleId=locked["cycleId"])
                page.goto(locked["playUrl"])
                expect(page.locator("#answer-form")).to_be_hidden()
                expect(page.locator("#prompt")).to_contain_text("管理密码")
                expect(page.locator("#client-info")).to_contain_text("未授权")
                page.set_viewport_size({"width": 390, "height": 844})
                assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                page.screenshot(path=str(output / "unlicensed-lock-only.png"), full_page=True, caret="initial")
                assert worker.call("password", password=PASSWORD)["authorized"]
                worker.call("restored", cycleId=locked["cycleId"])
                worker.ready("Exempt")
                worker.close()
                worker = None
                print(json.dumps({"unlicensed_lock_only": "passed", "password_restore": "passed"}), flush=True)

                server = start_server()
                page.set_viewport_size({"width": 1440, "height": 1000})
                page.goto(address + "/setup")
                parent_password = secrets.token_urlsafe(20)
                page.locator('[name="username"]').fill("offline-parent")
                page.locator('[name="password"]').fill(parent_password)
                page.locator('[name="confirm"]').fill(parent_password)
                page.get_by_role("button", name="创建账号").click()
                page.wait_for_url("**/login")
                page.locator('[name="username"]').fill("offline-parent")
                page.locator('[name="password"]').fill(parent_password)
                page.get_by_role("button", name="进入管理台").click()
                page.wait_for_url(address + "/")
                grants = {}
                for term in ("month_1", "month_6", "year_1", "perpetual"):
                    page.goto(address + "/licenses")
                    page.get_by_label("客户端机器码").fill(machine)
                    page.locator('[name="term"]').select_option(term)
                    page.get_by_label("备注（可选）").fill("离线客户端验证")
                    page.get_by_role("button", name="预览有效期").click()
                    page.get_by_role("button", name="生成并显示授权码").click()
                    grants[term] = page.locator("#new-license-code").input_value()
                    assert grants[term].startswith("QL1.")
                page.screenshot(path=str(output / "licenses-desktop.png"), full_page=True, caret="initial")
                page.set_viewport_size({"width": 390, "height": 844})
                assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                page.screenshot(path=str(output / "licenses-mobile.png"), full_page=True, caret="initial")
                server.terminate()
                server.wait(timeout=10)
                server = None

                configure(binary, client, licenseCode=grants["perpetual"])
                page.set_viewport_size({"width": 1440, "height": 1000})
                for kind in ("single_choice", "multiple_choice", "true_false", "short_text"):
                    worker = Worker(binary, client)
                    state = worker.ready("Counting")
                    assert state["license"]["authorized"] and not state["lockOnly"] and not state["connected"]
                    worker.call("activate", expect_ok=False, licenseCode="QL1.invalid.invalid")
                    assert worker.call("status")["status"]["license"]["authorized"]
                    worker.close()
                    prepare_due(client, kind)
                    worker = Worker(binary, client)
                    state = worker.ready("StartingQuiz")
                    worker.call("started", cycleId=state["cycleId"])
                    page.goto(state["playUrl"])
                    expect(page.locator("#submit-answer")).to_be_enabled()
                    expect(page.locator("#client-info")).to_contain_text("离线运行")
                    page.set_viewport_size({"width": 390, "height": 844})
                    assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                    page.screenshot(path=str(output / ("offline-" + kind + ".png")), full_page=True, caret="initial")
                    current = worker.call("status")["status"]
                    request = urllib.request.Request(current["playUrl"].split("/play/")[0] + "/api/quiz/current", headers={"Authorization": "Bearer " + current["token"]})
                    with urllib.request.urlopen(request) as response:
                        question = json.load(response)["question"]
                    correct = answers[question["id"]]
                    if kind == "short_text":
                        for field in page.locator('[name="blank"]').all():
                            field.fill("wrong")
                    elif kind == "multiple_choice":
                        page.locator('[name="choice"]').last.check()
                    else:
                        wrong = next(item["id"] for item in question["options"] if item["id"] not in correct["choiceIds"])
                        page.locator('[name="choice"][value="' + wrong + '"]').check()
                    page.get_by_role("button", name="提交答案").click()
                    expect(page.locator("#status")).to_contain_text("这题还不对")
                    with urllib.request.urlopen(request) as response:
                        question = json.load(response)["question"]
                    answer = answers[question["id"]]
                    if question["kind"] == "short_text":
                        for index, accepted in enumerate(answer["blanks"]):
                            page.locator('[name="blank"]').nth(index).fill(accepted[0])
                    else:
                        for choice in answer["choiceIds"]:
                            page.locator('[name="choice"][value="' + choice + '"]').check()
                    page.get_by_role("button", name="提交答案").click()
                    expect(page.locator("#status")).to_contain_text("本轮已通过")
                    assert worker.call("authorize", token=state["token"])["authorized"]
                    worker.call("restored", cycleId=state["cycleId"])
                    worker.ready("Counting")
                    worker.close()
                    worker = None
                print(json.dumps({"four_terms": "passed", "first_activation_offline": "passed", "four_kinds": "passed"}), flush=True)

                server = start_server()
                seed_test_questions(directory / "server/quizlock.sqlite3")
                page.set_viewport_size({"width": 1440, "height": 1000})
                page.goto(address + "/devices")
                page.get_by_label("设备名称").fill("离线客户端验证")
                page.get_by_role("button", name="生成一次性登记凭据").click()
                registration = page.locator(".transfer-code").inner_text()
                configure(binary, client, serverUrl=address, registrationCode=registration)
                worker = Worker(binary, client)
                for _ in range(150):
                    state = worker.call("status")["status"]
                    if state["connected"] and state["pendingAnswers"] == 0 and state["questionCount"] == 16:
                        break
                    time.sleep(0.1)
                else:
                    raise AssertionError(state)
                assert state["license"]["lastCalibratedAt"]
                expect(page.locator("[data-device-online]")).to_have_text("在线", timeout=12000)
                expect(page.locator("[data-device-license]")).to_contain_text("永久", timeout=12000)
                page.screenshot(path=str(output / "client-online.png"), full_page=True, caret="initial")
                page.goto(address + "/mistakes")
                assert "答错 4 次" in page.locator("main").inner_text()
                settings = {"useLocal": True, "policy": {"intervalSeconds": 60, "questionScopes": [{"grades": [2], "subjectIds": [2], "semesters": ["upper"], "lessonRange": {"textbookId": 1001, "fromLessonId": 1001, "toLessonId": 1002}}]}}
                before = worker.call("status")["status"]
                worker.call("saveSettings", expect_ok=False, password="wrong", settings=settings)
                worker.call("saveSettings", password=PASSWORD, settings=settings)
                saved = worker.call("settings")["settings"]
                assert saved["useLocal"] and saved["policy"]["intervalSeconds"] == 60
                assert saved["policy"]["questionScopes"][0]["lessonIds"] == [1001, 1002]
                worker.call("changePassword", password=PASSWORD, newPassword="changed-smoke-password-4421")
                after = worker.call("status")["status"]
                assert after["cycleId"] == before["cycleId"] and after["mode"] == "enabled" and not after["restoreAuthorized"]
                worker.close()
                next_cycle(client)
                worker = Worker(binary, client)
                local = worker.ready("Counting")
                assert local["intervalSeconds"] == 60 and local["settingsSource"] == "local"
                worker.close()
                with closing(sqlite3.connect(client / "client.sqlite3")) as database:
                    pool = json.loads(database.execute("SELECT pool FROM cycles WHERE id=?", (local["cycleId"],)).fetchone()[0])
                    assert len(pool) == 8 and all(item["question"]["id"].startswith("browser-fixture-") for item in pool)
                next_cycle(client, remove_license=True)
                worker = Worker(binary, client)
                worker.ready("Counting")
                worker.close()
                prepare_due(client)
                worker = Worker(binary, client)
                state = worker.ready("StartingQuiz")
                worker.call("started", cycleId=state["cycleId"])
                for _ in range(100):
                    current = worker.call("status")["status"]
                    if current["connected"]:
                        break
                    time.sleep(0.1)
                page.goto(address + "/devices")
                expect(page.locator("[data-device-license]")).to_contain_text("未授权", timeout=12000)
                page.locator("[data-device-name]").click()
                page.get_by_role("button", name="无条件解锁并停用本次守护", exact=True).click()
                restoring = worker.ready("Restoring")
                assert restoring["restoreAuthorized"] and restoring["mode"] == "suspended"
                worker.call("restored", cycleId=restoring["cycleId"])
                worker.ready("Exempt")
                worker.close()
                worker = None
                page.goto(address + "/devices")
                expect(page.locator("[data-device-online]")).to_have_text("离线", timeout=25000)
                page.set_viewport_size({"width": 390, "height": 844})
                assert not page.evaluate("document.documentElement.scrollWidth > window.innerWidth")
                page.screenshot(path=str(output / "client-offline-mobile.png"), full_page=True, caret="initial")
                assert not errors, errors
                browser.close()
                print(json.dumps({"automatic_reconnect": "passed", "offline_answers_uploaded": "passed", "local_settings": "passed", "password_change": "passed", "force_unlock_unlicensed": "passed", "server_presence": "passed", "page_errors": errors, "screenshots": str(output)}, ensure_ascii=False), flush=True)
        finally:
            if worker is not None:
                worker.close()
            if server is not None:
                server.terminate()
                server.wait(timeout=10)
            log.close()


if __name__ == "__main__":
    main()
