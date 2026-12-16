#Requires -RunAsAdministrator
param([string]$ManagedUser,[string]$ServerUrl='',[string]$RegistrationCode='')
$ErrorActionPreference='Stop'
if(![Environment]::Is64BitProcess){throw '请使用64位管理员PowerShell安装客户端。'}
$taskFrameworkRelease=(Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full' -ErrorAction SilentlyContinue).Release
if(!$taskFrameworkRelease -or $taskFrameworkRelease -lt 528040){throw '客户端需要.NET Framework 4.8；Windows 11已自带，请先准备符合要求的Windows环境。'}
$taskVCRedist=Join-Path $PSScriptRoot 'Prerequisites\vc_redist.x64.exe'
if(!(Test-Path -LiteralPath $taskVCRedist -PathType Leaf) -or (Get-FileHash -LiteralPath $taskVCRedist -Algorithm SHA256).Hash -ne '843068991DAAA1F73AD9F6239BCE4D0F6A07A51F18C37EA2A867E9BECA71295C'){throw '离线安装包缺少VC++运行库，或文件摘要不匹配。'}
$taskRuntimeReady=$false
try {
    $taskInstalledRuntime=Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\VisualStudio\14.0\VC\Runtimes\x64' -ErrorAction Stop
    $taskRuntimeReady=$taskInstalledRuntime.Installed -eq 1 -and [version]($taskInstalledRuntime.Version.TrimStart('v')) -ge [version]'14.51.36247.0'
} catch { $taskRuntimeReady=$false }
if(!$taskRuntimeReady){
    $taskPrerequisite=Start-Process -FilePath $taskVCRedist -ArgumentList '/install','/quiet','/norestart' -WindowStyle Hidden -Wait -PassThru
    if($taskPrerequisite.ExitCode -eq 3010){Write-Output 'VC++运行库已离线安装，需要重启Windows后重新运行本脚本完成客户端安装。';exit 0}
    if($taskPrerequisite.ExitCode -ne 0){throw ('VC++离线运行库安装失败，退出码：'+$taskPrerequisite.ExitCode)}
}
$taskInstallRoot=[IO.Path]::GetFullPath((Join-Path $env:ProgramFiles 'QuizLock'))
$taskPrivateRoot=[IO.Path]::GetFullPath((Join-Path $env:ProgramData 'QuizLock'))
$taskDataRoot=[IO.Path]::GetFullPath((Join-Path $env:ProgramData 'QuizLock\client'))
foreach($taskDirectory in @($taskInstallRoot,$taskPrivateRoot,$taskDataRoot)) {
    if((Test-Path -LiteralPath $taskDirectory) -and ((Get-Item -LiteralPath $taskDirectory -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw '安装目录不能是目录链接。' }
    if(Test-Path -LiteralPath $taskDirectory) {
        if(Get-ChildItem -LiteralPath $taskDirectory -Recurse -Force | Where-Object { $_.Attributes -band [IO.FileAttributes]::ReparsePoint } | Select-Object -First 1) { throw '安装及私有数据目录中不能包含链接。' }
    }
}
if(!$ManagedUser){$ManagedUser=Read-Host '受管 Windows 账户名（例如 电脑名\孩子）'}
$taskSid=([Security.Principal.NTAccount]$ManagedUser).Translate([Security.Principal.SecurityIdentifier])
if($taskSid.IsWellKnown([Security.Principal.WellKnownSidType]::LocalSystemSid)){throw '受管账户不能是系统服务账户。'}
if(Get-Service -Name QuizLock -ErrorAction SilentlyContinue){Stop-Service -Name QuizLock -Force}
foreach($taskName in @('SafeExamBrowser','SafeExamBrowser.Client','QuizLock.Agent')){
    Get-Process -Name $taskName -ErrorAction SilentlyContinue|ForEach-Object{try{if($_.Path.StartsWith($taskInstallRoot+'\',[StringComparison]::OrdinalIgnoreCase)){Stop-Process -Id $_.Id -Force}}catch{}}
}
New-Item -ItemType Directory -Path $taskInstallRoot,$taskDataRoot -Force | Out-Null
$taskProgramAcl=New-Object Security.AccessControl.DirectorySecurity
$taskProgramAcl.SetAccessRuleProtection($true,$false)
foreach($taskIdentity in @('S-1-5-18','S-1-5-32-544')){$taskProgramAcl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule(([Security.Principal.SecurityIdentifier]$taskIdentity),'FullControl','ContainerInherit,ObjectInherit','None','Allow')))}
$taskProgramAcl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule(([Security.Principal.SecurityIdentifier]'S-1-5-32-545'),'ReadAndExecute','ContainerInherit,ObjectInherit','None','Allow')))
$taskProgramAcl.SetOwner([Security.Principal.SecurityIdentifier]'S-1-5-32-544')
Set-Acl -LiteralPath $taskInstallRoot -AclObject $taskProgramAcl
foreach($taskPart in @('Service','Runtime','Agent','Engine','Licenses')) {
    $taskSource=Join-Path $PSScriptRoot $taskPart
    if(!(Test-Path -LiteralPath $taskSource -PathType Container)){throw "安装包缺少 $taskPart。"}
    Copy-Item -LiteralPath $taskSource -Destination $taskInstallRoot -Recurse -Force
}
foreach($taskScript in @('configure-client.ps1','uninstall-client.ps1')){Copy-Item -LiteralPath (Join-Path $PSScriptRoot $taskScript) -Destination $taskInstallRoot -Force}
foreach($taskNotice in @('SEB-LICENSE.txt','使用说明.md','初始题库核对.md','授权部署说明.md','版本更新说明.md','version.json')){Copy-Item -LiteralPath (Join-Path $PSScriptRoot $taskNotice) -Destination $taskInstallRoot -Force}
$taskAcl=New-Object Security.AccessControl.DirectorySecurity
$taskAcl.SetAccessRuleProtection($true,$false)
foreach($taskIdentity in @('S-1-5-18','S-1-5-32-544')){
    $taskRule=New-Object Security.AccessControl.FileSystemAccessRule(([Security.Principal.SecurityIdentifier]$taskIdentity),'FullControl','ContainerInherit,ObjectInherit','None','Allow')
    $taskAcl.AddAccessRule($taskRule)
}
$taskAcl.SetOwner([Security.Principal.SecurityIdentifier]'S-1-5-32-544')
Set-Acl -LiteralPath $taskPrivateRoot -AclObject $taskAcl
Set-Acl -LiteralPath $taskDataRoot -AclObject $taskAcl
$taskHost=@{installRoot=$taskInstallRoot;dataDirectory=$taskDataRoot;managedUserSid=$taskSid.Value}|ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $taskDataRoot 'host.json'),$taskHost,(New-Object Text.UTF8Encoding($false)))
& (Join-Path $taskInstallRoot 'configure-client.ps1') -ServerUrl $ServerUrl -RegistrationCode $RegistrationCode -SetPassword -NoRestart
$taskBinary='"'+(Join-Path $taskInstallRoot 'Service\SafeExamBrowser.Service.exe')+'"'
if(!(Get-Service -Name QuizLock -ErrorAction SilentlyContinue)){
    & sc.exe create QuizLock binPath= $taskBinary start= auto DisplayName= '答题锁屏服务'
    if($LASTEXITCODE -ne 0){throw '注册答题锁屏服务失败。'}
}
& sc.exe config QuizLock start= auto | Out-Null
if($LASTEXITCODE -ne 0){throw '设置答题锁屏服务开机自动启动失败。'}
$taskService=Get-CimInstance Win32_Service -Filter "Name='QuizLock'"
if($taskService.StartMode -ne 'Auto'){throw '答题锁屏服务未设置为开机自动启动，安装未完成。'}
& sc.exe failure QuizLock reset= 86400 actions= restart/5000/restart/10000/restart/30000 | Out-Null
if($LASTEXITCODE -ne 0){throw '设置答题锁屏服务故障自动重启失败。'}
$taskShell=New-Object -ComObject WScript.Shell
foreach($taskShortcutDirectory in @([Environment]::GetFolderPath('CommonPrograms'),[Environment]::GetFolderPath('CommonDesktopDirectory'))){
    $taskShortcut=$taskShell.CreateShortcut((Join-Path $taskShortcutDirectory '答题锁屏.lnk'))
    $taskShortcut.TargetPath=Join-Path $taskInstallRoot 'Agent\QuizLock.Agent.exe'
    $taskShortcut.Arguments='--settings'
    $taskShortcut.WorkingDirectory=Join-Path $taskInstallRoot 'Agent'
    $taskShortcut.Save()
}
Start-Service -Name QuizLock
(Get-Service -Name QuizLock).WaitForStatus('Running',[TimeSpan]::FromSeconds(30))
Write-Output '安装完成，已设置开机自动启动；受管账户登录后自动启动托盘助手。默认每300秒锁屏；授权后按范围出题，未授权只锁屏。停用仅对本次运行有效，程序重新启动后自动开启守护。'
