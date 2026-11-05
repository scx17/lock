"""使用临时发行密钥构建浏览器测试程序，不读取正式签发私钥。"""

import os
from pathlib import Path
import subprocess


ROOT = Path(__file__).resolve().parents[1]


def prepare_test_programs(directory, client=False):
    directory = Path(directory).resolve() / "test-programs"
    directory.mkdir(parents=True, exist_ok=True)
    go = Path(os.environ["LOCALAPPDATA"]) / "QuizLock/tools/go1.27.3/go/bin/go.exe"
    private = directory / "test-signing.pem"
    public = directory / "test-public.txt"
    environment = dict(os.environ, CGO_ENABLED="0", GOOS="windows", GOARCH="amd64")

    def run(arguments):
        result = subprocess.run(arguments, cwd=ROOT / "server", env=environment, text=True, encoding="utf-8", capture_output=True)
        if result.returncode:
            raise RuntimeError(result.stderr or "测试程序构建失败")

    run([str(go), "run", "./cmd/quizlock-server", "license-keygen", "--private-key-file", str(private), "--public-key-file", str(public)])
    key = public.read_text(encoding="utf-8").strip()
    assert len(bytes.fromhex(key)) == 32
    linker = "-s -w -X main.version=0.6.0-test -X quizlock.local/server/internal/license.publicKeyText=" + key
    server = directory / "quizlock-server.exe"
    run([str(go), "build", "-trimpath", "-ldflags", linker, "-o", str(server), "./cmd/quizlock-server"])
    engine = directory / "quizlock-client.exe"
    if client:
        run([str(go), "build", "-trimpath", "-ldflags", linker, "-o", str(engine), "./cmd/quizlock-client"])
    return server, engine, private
