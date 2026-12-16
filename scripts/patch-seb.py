"""只在固定 SEB 提交的独立构建副本中接入离线客户端，不修改原依赖目录。"""

import argparse
from pathlib import Path
import xml.etree.ElementTree as ET


def replace_once(path, old, new):
    text = path.read_text(encoding="utf-8-sig")
    if text.count(old) != 1:
        raise RuntimeError(f"源码版本或接入锚点不匹配：{path.name}")
    path.write_bytes(text.replace(old, new).encode("utf-8"))


def method(path, signature, body):
    text = path.read_text(encoding="utf-8-sig")
    start = text.index(signature)
    opening = text.index("{", start)
    depth = 1
    index = opening + 1
    while depth:
        if text[index] == "{":
            depth += 1
        elif text[index] == "}":
            depth -= 1
        index += 1
    replacement = "" if body is None else signature + "\n\t\t{\n" + body + "\n\t\t}"
    path.write_bytes((text[:start] + replacement + text[index:]).encode("utf-8"))


def project(path, files=(), references=()):
    namespace = "http://schemas.microsoft.com/developer/msbuild/2003"
    ET.register_namespace("", namespace)
    tag = lambda value: "{" + namespace + "}" + value
    tree = ET.parse(path)
    group = ET.SubElement(tree.getroot(), tag("ItemGroup"))
    for file in files:
        ET.SubElement(group, tag("Compile"), Include=str(file))
    for name, hint in references:
        element = ET.SubElement(group, tag("Reference"), Include=name)
        if hint:
            ET.SubElement(element, tag("HintPath")).text = str(hint)
            ET.SubElement(element, tag("Private")).text = "True"
    tree.write(path, encoding="utf-8", xml_declaration=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--project", type=Path, required=True)
    args = parser.parse_args()
    root, product = args.source.resolve(), args.project.resolve()
    if not root.is_relative_to(product / "output/client-build") or not (root / ".quizlock-build-source").is_file():
        raise RuntimeError("只允许修改本项目 output/client-build 中的构建副本")
    communication = root / "SafeExamBrowser.Communication"
    contracts = root / "SafeExamBrowser.Communication.Contracts"
    service = root / "SafeExamBrowser.Service"
    client = root / "SafeExamBrowser.Client"
    runtime = root / "SafeExamBrowser.Runtime"
    replace_once(root / "SafeExamBrowser.Configuration.Contracts/AppConfig.cs", "net.pipe://localhost/safeexambrowser", "net.pipe://localhost/quizlock")
    replace_once(root / "SafeExamBrowser.Configuration.Contracts/AppConfig.cs", "safe_exam_browser_runtime_mutex", "quizlock_runtime_mutex")
    values = root / "SafeExamBrowser.Configuration/ConfigurationData/DataValues.cs"
    for location in ("LocalApplicationData", "ApplicationData", "CommonApplicationData"):
        replace_once(values, f"Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.{location}), nameof(SafeExamBrowser))", f'Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.{location}), "QuizLock", "SEB")')
    replace_once(runtime / "App.cs", "\t\t\t\tStartApplication();", '\t\t\t\tvar arguments = Environment.GetCommandLineArgs();\n\t\t\t\tif (arguments.Length != 2 || !global::QuizLock.Windows.ControlClient.Profile(arguments[1])) return;\n\t\t\t\tStartApplication();')
    configuration = runtime / "Operations/Session/ConfigurationOperation.cs"
    method(configuration, "public override OperationResult Perform()", '''            if (!TryInitializeSettingsUri(out var uri, out var source) || source != UriSource.CommandLine || !global::QuizLock.Windows.ControlClient.Profile(uri.LocalPath)) return OperationResult.Failed;
            StatusChanged?.Invoke(TextKey.OperationStatus_InitializeConfiguration);
            return LoadSettingsForStartup(uri, source);''')
    method(configuration, "private OperationResult LoadSettingsForStartup(Uri uri, UriSource source)", '''            var status = TryLoadSettings(uri, UriSource.CommandLine, out var password, out var settings);
            return status.HasValue ? DetermineLoadResult(uri, UriSource.CommandLine, settings, status.Value, password) : OperationResult.Failed;''')
    method(configuration, "public override OperationResult Repeat()", "            return OperationResult.Failed;")
    method(configuration, "private OperationResult LoadDefaultSettings()", None)
    method(configuration, "private OperationResult LoadSettingsForReconfiguration(Uri uri)", None)
    replace_once(service / "Service.cs", "ServiceName = nameof(SafeExamBrowser);", 'ServiceName = "QuizLock";')
    replace_once(service / "Installer.cs", "service.ServiceName = nameof(SafeExamBrowser);", 'service.ServiceName = "QuizLock";')
    replace_once(service / "Installer.cs", 'service.DisplayName = "Safe Exam Browser Service";', 'service.DisplayName = "答题锁屏服务";')
    replace_once(service / "Service.cs", "\t\t\tif (!success)", "\t\t\tif (success) global::QuizLock.Windows.ServiceRuntime.Start(() => instances.ServiceController.QuizLockSessionRunning);\n\n\t\t\tif (!success)")
    replace_once(service / "Service.cs", "\t\t\tinstances?.ServiceController?.Terminate();", "\t\t\tglobal::QuizLock.Windows.ServiceRuntime.Stop();\n\t\t\tinstances?.ServiceController?.Terminate();")
    replace_once(service / "Communication/ServiceHost.cs", "internal class ServiceHost : BaseHost, IServiceHost", "internal partial class ServiceHost : BaseHost, IServiceHost")
    replace_once(service / "ServiceController.cs", "\t\tprivate bool SessionIsRunning", "\t\tinternal bool QuizLockSessionRunning => SessionIsRunning;\n\n\t\tprivate bool SessionIsRunning")
    replace_once(service / "ServiceController.cs", "\t\t\tif (!SessionIsRunning)", "\t\t\tif (global::QuizLock.Windows.ServiceRuntime.Active && !global::QuizLock.Windows.ServiceRuntime.MatchesSession(args.Configuration.UserSid, args.Configuration.Settings.Browser.StartUrl)) return;\n\t\t\tif (!SessionIsRunning)")
    replace_once(service / "ServiceController.cs", "\t\tprivate void ServiceHost_SessionStopRequested(SessionStopEventArgs args)\n\t\t{", "\t\tprivate void ServiceHost_SessionStopRequested(SessionStopEventArgs args)\n\t\t{\n\t\t\tif (global::QuizLock.Windows.ServiceRuntime.Active && !global::QuizLock.Windows.ServiceRuntime.AllowStop()) return;")
    anchor = "\t\t\thost.AddServiceEndpoint(typeof(ICommunication), new NetNamedPipeBinding(NetNamedPipeSecurityMode.Transport), address);"
    extra = """
            if (communicationObject is global::SafeExamBrowser.Communication.Contracts.QuizLock.IQuizLockCommunication)
            {
                var quizBinding = new NetNamedPipeBinding(NetNamedPipeSecurityMode.Transport) { MaxReceivedMessageSize = 1048576 };
                quizBinding.ReaderQuotas.MaxStringContentLength = 1048576;
                host.AddServiceEndpoint(typeof(global::SafeExamBrowser.Communication.Contracts.QuizLock.IQuizLockCommunication), quizBinding, address + "/quizlock");
            }
"""
    replace_once(communication / "Hosts/HostObjectFactory.cs", anchor, anchor + extra)
    base = client / "Responsibilities/ClientResponsibility.cs"
    method(base, "protected bool IsValidQuitPassword(string password)", "\t\t\tvar valid = global::QuizLock.Windows.ControlClient.Password(password);\n\t\t\tif (valid) Context.QuitPasswordValidated = true;\n\t\t\treturn valid;")
    replace_once(base, "\t\tprotected bool TryRequestShutdown()\n\t\t{", "\t\tprotected bool TryRequestShutdown()\n\t\t{\n\t\t\tif (!global::QuizLock.Windows.ControlClient.Authorized(Settings.Browser.StartUrl)) return false;")
    shell = client / "Responsibilities/ShellResponsibility.cs"
    replace_once(shell, "\t\tprivate readonly IActionCenter actionCenter;", "\t\tprivate global::QuizLock.Windows.QuizSession quizSession;\n\t\tprivate readonly IActionCenter actionCenter;")
    replace_once(shell, "\t\tprivate void RegisterEvents()\n\t\t{", "\t\tprivate void RegisterEvents()\n\t\t{\n\t\t\tquizSession = new global::QuizLock.Windows.QuizSession(Settings.Browser.StartUrl, () => TryRequestShutdown());")
    replace_once(shell, "\t\tprivate void DeregisterEvents()\n\t\t{", "\t\tprivate void DeregisterEvents()\n\t\t{\n\t\t\tquizSession?.Dispose();")
    method(shell, "private bool TryInitiateShutdown()", """            var dialog = uiFactory.CreatePasswordDialog("密码正确后停用本次守护；程序重新启动后自动开启，断网不会重新启用。", "管理密码与本次停用");
            var result = dialog.Show();
            if (!result.Success || !IsValidQuitPassword(result.Password)) return false;
            return TryRequestShutdown();""")
    for name in ("private bool TryConfirmShutdown()", "private bool TryValidateQuitPassword()"):
        method(shell, name, None)
    browser = client / "Responsibilities/BrowserResponsibility.cs"
    text = browser.read_text(encoding="utf-8-sig")
    import re
    signatures = re.findall(r"private void \w*Configuration\w*\([^\n]*\)", text)
    for signature in signatures:
        if "Requested" in signature:
            method(browser, signature, '\t\t\targs.AllowDownload = false;\n\t\t\tLogger.Warn("答题客户端不接受界面配置重载。");')
    method(browser, "private bool IsAllowedToReconfigure(string url)", None)
    method(browser, "private void Browser_ConfigurationDownloadFinished(bool success, string url, string filePath = null)", None)
    library = product / "client/QuizLock.Windows/bin/x64/Release/QuizLock.Windows.dll"
    project(contracts / "SafeExamBrowser.Communication.Contracts.csproj", [product / "client/Communication/IQuizLockCommunication.cs"])
    project(communication / "SafeExamBrowser.Communication.csproj", references=[("System.Runtime.Serialization", None)])
    project(service / "SafeExamBrowser.Service.csproj", [product / "client/Communication/ServiceHost.QuizLock.cs"], [("QuizLock.Windows", library)])
    project(client / "SafeExamBrowser.Client.csproj", references=[("QuizLock.Windows", library)])
    project(runtime / "SafeExamBrowser.Runtime.csproj", references=[("QuizLock.Windows", library)])


if __name__ == "__main__":
    main()
