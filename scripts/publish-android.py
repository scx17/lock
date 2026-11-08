"""构建 Android 测试包，执行单元测试及 Lint，并输出摘要。"""

from __future__ import annotations

import hashlib
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[1]
PROJECT = ROOT / "client/android"


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version-name", help="Android 版本名，例如 0.2.1-dev")
    parser.add_argument("--version-code", type=int, help="递增的 Android 版本编号")
    parser.add_argument("--go", default=shutil.which("go"), help="Go 1.27.3 工具链")
    args = parser.parse_args()
    if (args.version_name is None) != (args.version_code is None):
        parser.error("请同时指定 --version-name 和 --version-code")
    environment = dict(os.environ)
    if not environment.get("ANDROID_HOME") and not environment.get("ANDROID_SDK_ROOT"):
        sdk = Path.home() / "Android/Sdk"
        if sdk.is_dir():
            environment["ANDROID_HOME"] = str(sdk)
    wrapper = PROJECT / ("gradlew.bat" if os.name == "nt" else "gradlew")
    properties = [] if args.version_name is None else ["-PquizlockVersionName=" + args.version_name, "-PquizlockVersionCode=" + str(args.version_code)]
    core_command = [sys.executable, str(ROOT / "scripts/build-mobile-core.py")]
    if args.go:
        core_command += ["--go", args.go]
    subprocess.run(core_command, cwd=ROOT, env=environment, check=True)
    subprocess.run([str(wrapper), ":app:assembleDebug", ":app:assembleDebugAndroidTest",
                    ":app:testDebugUnitTest", ":app:lintDebug", "--console=plain"] + properties,
                   cwd=PROJECT, env=environment, check=True)
    output = ROOT / "output/android"
    output.mkdir(parents=True, exist_ok=True)
    metadata = json.loads((PROJECT / "app/build/outputs/apk/debug/output-metadata.json").read_text())
    version = metadata["elements"][0]["versionName"]
    apk = output / f"quizlock-android-{version}-debug.apk"
    shutil.copy2(PROJECT / "app/build/outputs/apk/debug/app-debug.apk", apk)
    digest = hashlib.sha256(apk.read_bytes()).hexdigest()
    (output / "SHA256SUMS").write_text(f"{digest}  {apk.name}\n", encoding="utf-8")
    print(f"Android 测试包：{apk}")
    print(f"SHA-256：{digest}")


if __name__ == "__main__":
    main()
