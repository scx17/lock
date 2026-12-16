"""在已安装新版的真实 Android 上验证共享引擎；测试状态和用户状态使用独立目录。"""

import argparse
from pathlib import Path
import hashlib
import json
import os
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
PACKAGE = 'cn.quizlock.android'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--serial', required=True)
    parser.add_argument('--adb', default=str(Path.home() / 'Android/Sdk/platform-tools/adb'))
    parser.add_argument('--go', default=shutil.which('go'))
    parser.add_argument('--issuer-key', type=Path, default=ROOT / 'runtime/license-issuer/signing-key.pem')
    args = parser.parse_args()
    if args.serial.startswith('emulator-'):
        parser.error('用户要求只使用真实设备，不运行模拟器')
    if not args.go or not args.issuer_key.is_file():
        parser.error('请准备 Go 1.27.3 和私有测试签发密钥；密钥不写入 APK 或日志')
    adb = [args.adb, '-s', args.serial]
    def run(values, **kwargs):
        return subprocess.run(adb + values, check=True, capture_output=True, timeout=180, **kwargs)
    if run(['shell', 'getprop', 'ro.kernel.qemu'], text=True).stdout.strip() == '1':
        parser.error('拒绝模拟设备')
    apk = ROOT / 'client/android/app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk'
    if not apk.is_file():
        parser.error('请先运行 publish-android.py 构建正式 APK 和测试 APK')
    output = ROOT / 'output/smoke-android-parity'
    output.mkdir(parents=True, exist_ok=True)
    machine = hashlib.sha256(('quizlock-isolated-test\n' + args.serial).encode()).hexdigest()
    with tempfile.TemporaryDirectory(prefix='.android-parity-sign-', dir=ROOT / 'server') as directory:
        source = Path(directory) / 'main.go'
        source.write_text('''package main
import("os";"fmt";"time";"bytes";"crypto/ed25519";"quizlock.local/server/internal/license")
func main(){
 key,e:=license.LoadPrivateKey(os.Args[1]);if e!=nil{panic(e)}
 if !bytes.Equal(key.Public().(ed25519.PublicKey),license.DefaultVerifier().PublicKey){panic("测试签发密钥与客户端公钥不匹配")}
 now:=time.Now().UTC();code,e:=license.Sign(license.Claims{Version:1,LicenseID:"android-isolated-parity",ProductID:license.ProductID,MachineID:os.Args[2],Term:"perpetual",IssuedAt:now,StartsAt:now.Add(-time.Minute)},key)
 if e!=nil{panic(e)};fmt.Print(code)
}
''')
        signed = subprocess.run([args.go, 'run', '.', str(args.issuer_key.resolve()), machine], cwd=directory, check=True, capture_output=True, text=True).stdout.strip()
    installed = False
    try:
        result = subprocess.run(adb + ['install', '-r', str(apk)], capture_output=True, text=True, timeout=60)
        if result.returncode:
            (output / 'install.log').write_text(result.stdout + result.stderr)
            raise RuntimeError('手机拒绝独立测试包安装，未重试，未修改实际守护数据')
        installed = True
        result = run(['shell', 'am', 'instrument', '-w', '-e', 'machineId', machine, '-e', 'licenseCode', signed,
                      PACKAGE + '.test/' + PACKAGE + '.SmokeInstrumentation'], text=True)
        (output / 'instrumentation.log').write_text(result.stdout + result.stderr)
        if 'INSTRUMENTATION_RESULT: result=PASS' not in result.stdout:
            raise RuntimeError('共享引擎真机验证失败，请查看独立测试日志')
        report = {'result': 'PASS', 'serial': args.serial, 'model': run(['shell', 'getprop', 'ro.product.model'], text=True).stdout.strip(),
                  'checks': ['真实JNI', '隔离本地状态', '离线判题', '错题换题', '30秒停留', '一次性奖励', '休息30分钟', '暂停题目计时', '密码停用', '免密启用'],
                  'timing': '测试APK中的可控时钟，不代表完整自然间隔实跑'}
        (output / 'result.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
        print(json.dumps(report, ensure_ascii=False))
    finally:
        if installed:
            subprocess.run(adb + ['uninstall', PACKAGE + '.test'], capture_output=True, timeout=30)


if __name__ == '__main__':
    main()
