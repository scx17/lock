#Requires -RunAsAdministrator
param()
$ErrorActionPreference='Stop'
$taskInstallRoot=[IO.Path]::GetFullPath((Join-Path $env:ProgramFiles 'QuizLock'))
if([IO.Path]::GetFullPath($PSScriptRoot).TrimEnd('\') -ne $taskInstallRoot.TrimEnd('\')){throw '请运行已安装目录内的卸载脚本。'}
if(Get-Service -Name QuizLock -ErrorAction SilentlyContinue){Stop-Service -Name QuizLock -Force;& sc.exe delete QuizLock | Out-Null}
foreach($taskName in @('SafeExamBrowser','SafeExamBrowser.Client','QuizLock.Agent')){
    Get-Process -Name $taskName -ErrorAction SilentlyContinue|ForEach-Object{try{if($_.Path.StartsWith($taskInstallRoot+'\',[StringComparison]::OrdinalIgnoreCase)){Stop-Process -Id $_.Id -Force}}catch{}}
}
foreach($taskShortcutDirectory in @([Environment]::GetFolderPath('CommonPrograms'),[Environment]::GetFolderPath('CommonDesktopDirectory'))){
    $taskShortcut=Join-Path $taskShortcutDirectory '答题锁屏.lnk'
    if(Test-Path -LiteralPath $taskShortcut -PathType Leaf){Remove-Item -LiteralPath $taskShortcut}
}
Write-Output '已停止并移除客户端服务及快捷方式。程序文件和私有题库、密码及状态保留，可由管理员备份后处理。'
