#Requires -RunAsAdministrator
param([string]$ServerUrl='',[string]$RegistrationCode='',[switch]$SetPassword,[switch]$NoRestart)
$ErrorActionPreference='Stop'
$taskDataRoot=Join-Path $env:ProgramData 'QuizLock\client'
$taskHostPath=Join-Path $taskDataRoot 'host.json'
if(!(Test-Path -LiteralPath $taskHostPath -PathType Leaf)){throw '请先运行客户端安装脚本。'}
$taskConfig=Get-Content -LiteralPath $taskHostPath -Raw -Encoding UTF8 | ConvertFrom-Json
if(!$NoRestart -and (Get-Service -Name QuizLock -ErrorAction SilentlyContinue)){Stop-Service -Name QuizLock -Force}
$taskPasswordPlain=$null
try {
    if($SetPassword){
        $taskSecure=Read-Host '设置本地管理密码（10～72 个 UTF-8 字节）' -AsSecureString
        $taskPointer=[Runtime.InteropServices.Marshal]::SecureStringToBSTR($taskSecure)
        try{$taskPasswordPlain=[Runtime.InteropServices.Marshal]::PtrToStringBSTR($taskPointer)}finally{[Runtime.InteropServices.Marshal]::ZeroFreeBSTR($taskPointer)}
        $taskConfirm=Read-Host '再次输入本地管理密码' -AsSecureString
        $taskPointer=[Runtime.InteropServices.Marshal]::SecureStringToBSTR($taskConfirm)
        try{if([Runtime.InteropServices.Marshal]::PtrToStringBSTR($taskPointer) -cne $taskPasswordPlain){throw '两次密码不一致。'}}finally{[Runtime.InteropServices.Marshal]::ZeroFreeBSTR($taskPointer)}
    }
    $taskPayload=@{serverUrl=$ServerUrl;registrationCode=$RegistrationCode;password=$taskPasswordPlain}|ConvertTo-Json -Compress
    $taskProcess=New-Object Diagnostics.Process
    $taskProcess.StartInfo=New-Object Diagnostics.ProcessStartInfo
    $taskProcess.StartInfo.FileName=Join-Path $taskConfig.installRoot 'Engine\quizlock-client.exe'
    $taskProcess.StartInfo.Arguments='configure --data-dir "'+$taskConfig.dataDirectory+'"'
    $taskProcess.StartInfo.UseShellExecute=$false
    $taskProcess.StartInfo.CreateNoWindow=$true
    $taskProcess.StartInfo.WindowStyle='Hidden'
    $taskProcess.StartInfo.RedirectStandardInput=$true
    $taskProcess.StartInfo.RedirectStandardOutput=$true
    $taskProcess.StartInfo.RedirectStandardError=$true
    $taskProcess.Start()|Out-Null
    $taskWriter=New-Object IO.StreamWriter($taskProcess.StandardInput.BaseStream,(New-Object Text.UTF8Encoding($false)))
    $taskWriter.Write($taskPayload)
    $taskWriter.Close()
    $taskOutput=$taskProcess.StandardOutput.ReadToEnd()
    $taskError=$taskProcess.StandardError.ReadToEnd()
    $taskProcess.WaitForExit()
    if($taskProcess.ExitCode -ne 0){throw $taskError}
    $taskProcess.Dispose()
} finally {$taskPasswordPlain=$null;$taskPayload=$null}
if(!$NoRestart){Start-Service -Name QuizLock}
Write-Output '客户端配置已保存。'
