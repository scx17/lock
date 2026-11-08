"""将 Windows 共用的 Go 业务引擎构建为 Android 原生库。"""

import argparse
import os
from pathlib import Path
import shutil
import subprocess
import re

ROOT = Path(__file__).resolve().parents[1]
MOBILE_VERSION = "v0.0.0-20261011034528-197770444867"
NDK_VERSION = "28.2.13676358"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--go", default=shutil.which("go"))
    args = parser.parse_args()
    if not args.go:
        parser.error("请准备 Go 1.27.3 并通过 --go 指定工具链")
    tools = ROOT / "output/mobile-tools"
    tools.mkdir(parents=True, exist_ok=True)
    environment = dict(os.environ)
    sdk = Path(environment.get("ANDROID_HOME") or environment.get("ANDROID_SDK_ROOT") or Path.home() / "Android/Sdk")
    ndk = sdk / "ndk" / NDK_VERSION
    if not ndk.is_dir():
        parser.error(f"缺少固定 Android NDK {NDK_VERSION}：{ndk}")
    environment.update(ANDROID_HOME=str(sdk), ANDROID_NDK_HOME=str(ndk), GOBIN=str(tools))
    environment["PATH"] = os.pathsep.join((str(Path(args.go).resolve().parent), str(tools), environment.get("PATH", "")))
    suffix = ".exe" if os.name == "nt" else ""
    for name in ("gomobile", "gobind"):
        if not (tools / (name + suffix)).is_file():
            subprocess.run([args.go, "install", f"golang.org/x/mobile/cmd/{name}@{MOBILE_VERSION}"], cwd=ROOT / "server", env=environment, check=True)
    subprocess.run([str(tools / ("gomobile" + suffix)), "init"], cwd=ROOT / "server", env=environment, check=True)
    output = ROOT / "client/android/app/libs/quizlock-core.aar"
    output.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run([str(tools / ("gomobile" + suffix)), "bind", "-target=android/arm64", "-androidapi=30", "-javapkg=cn.quizlock.shared", "-o", str(output), "./mobilecore"],
                   cwd=ROOT / "server", env=environment, check=True)
    notices = ROOT / "client/android/app/build/generated/native-licenses/third-party"
    if notices.exists():
        shutil.rmtree(notices)
    notices.mkdir(parents=True)
    modules = subprocess.run([args.go, "list", "-m", "-f", "{{.Path}}|{{.Version}}|{{.Dir}}", "all"], cwd=ROOT / "server", env=environment, check=True, capture_output=True, text=True).stdout
    for line in modules.splitlines():
        name, version, directory = line.split("|", 2)
        if not version or not directory:
            continue
        for source in Path(directory).iterdir():
            if source.is_file() and re.match(r"^(LICENSE|COPYING|NOTICE|COPYRIGHT)(?:[-.].*)?$", source.name, re.I):
                destination = notices / (name + "@" + version) / source.name
                destination.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(source, destination)
    print(f"共用业务引擎：{output}")


if __name__ == "__main__":
    main()
