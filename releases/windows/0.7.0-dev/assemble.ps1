param([string]$OutputDirectory = $PSScriptRoot)

$ErrorActionPreference = 'Stop'
$taskPackageName = 'quizlock-windows-x64-0.7.0-dev.zip'
$taskHashes = @{}
foreach ($taskLine in (Get-Content -LiteralPath (Join-Path $PSScriptRoot 'SHA256SUMS'))) {
    if ($taskLine -notmatch '^([a-f0-9]{64})  ([^\\/]+)$') { throw 'SHA256SUMS 格式无效。' }
    $taskHashes[$Matches[2]] = $Matches[1]
}
$taskPartNames = @(1..6 | ForEach-Object { '{0}.{1:D3}' -f $taskPackageName, $_ })
if ($taskHashes.Count -ne 7 -or !$taskHashes.ContainsKey($taskPackageName)) { throw 'SHA256SUMS 缺少完整安装包信息。' }
foreach ($taskName in $taskPartNames) {
    $taskPartPath = Join-Path $PSScriptRoot $taskName
    if (!$taskHashes.ContainsKey($taskName) -or !(Test-Path -LiteralPath $taskPartPath -PathType Leaf)) { throw "缺少分卷：$taskName" }
    if ((Get-FileHash -LiteralPath $taskPartPath -Algorithm SHA256).Hash -ne $taskHashes[$taskName]) { throw "分卷 SHA-256 校验失败：$taskName" }
}

$taskOutputRoot = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Path $taskOutputRoot -Force | Out-Null
$taskOutputPath = Join-Path $taskOutputRoot $taskPackageName
if (Test-Path -LiteralPath $taskOutputPath) {
    if ((Get-FileHash -LiteralPath $taskOutputPath -Algorithm SHA256).Hash -eq $taskHashes[$taskPackageName]) {
        Write-Output "完整安装包已存在，SHA-256 校验通过：$taskOutputPath"
        return
    }
    throw '目标文件已存在且 SHA-256 不同，请选择其他输出目录。'
}
$taskOutput = [IO.File]::Open($taskOutputPath, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
try {
    foreach ($taskName in $taskPartNames) {
        $taskInput = [IO.File]::OpenRead((Join-Path $PSScriptRoot $taskName))
        try { $taskInput.CopyTo($taskOutput) } finally { $taskInput.Dispose() }
    }
} finally { $taskOutput.Dispose() }
if ((Get-FileHash -LiteralPath $taskOutputPath -Algorithm SHA256).Hash -ne $taskHashes[$taskPackageName]) { throw '完整安装包 SHA-256 校验失败。' }
Write-Output "完整安装包已合并，SHA-256 校验通过：$taskOutputPath"
