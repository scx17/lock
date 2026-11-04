param(
    [string]$GoPath,
    [string]$Version = "dev"
)

$ErrorActionPreference = 'Stop'
$taskProjectRoot = Split-Path -Parent $PSScriptRoot
$taskServerRoot = Join-Path $taskProjectRoot 'server'
if (!$GoPath) {
    $taskPortableGo = Join-Path $env:LOCALAPPDATA 'QuizLock\tools\go1.27.3\go\bin\go.exe'
    if (Test-Path -LiteralPath $taskPortableGo) {
        $GoPath = $taskPortableGo
    } else {
        $GoPath = (Get-Command go -ErrorAction Stop).Source
    }
}

$taskGoVersion = & $GoPath version
if ($LASTEXITCODE -ne 0 -or $taskGoVersion -notmatch 'go(\d+\.\d+\.\d+)') {
    throw '无法读取 Go 工具链版本。'
}
if ([version]$Matches[1] -lt [version]'1.27.3') {
    throw '构建需要 Go 1.27.3 或更新的受支持工具链。'
}

$taskOriginalCgo = $env:CGO_ENABLED
$taskOriginalGoOS = $env:GOOS
$taskOriginalGoArch = $env:GOARCH
Push-Location $taskServerRoot
try {
    $env:CGO_ENABLED = '0'
    $env:GOARCH = 'amd64'
    foreach ($taskTarget in @('windows', 'linux')) {
        $env:GOOS = $taskTarget
        $taskOutputDirectory = Join-Path $taskProjectRoot "output\server\$taskTarget-amd64"
        New-Item -ItemType Directory -Path $taskOutputDirectory -Force | Out-Null
        $taskFilename = if ($taskTarget -eq 'windows') { 'quizlock-server.exe' } else { 'quizlock-server' }
        $taskOutput = Join-Path $taskOutputDirectory $taskFilename
        & $GoPath build -trimpath -ldflags "-s -w -X main.version=$Version" -o $taskOutput './cmd/quizlock-server'
        if ($LASTEXITCODE -ne 0) { throw "$taskTarget 构建失败。" }
        Copy-Item -LiteralPath (Join-Path $taskServerRoot 'tizhuang-api-key.txt') -Destination (Join-Path $taskOutputDirectory 'tizhuang-api-key.txt') -Force
        Get-FileHash -LiteralPath $taskOutput -Algorithm SHA256 | Select-Object Path, Hash
    }
} finally {
    [Environment]::SetEnvironmentVariable('CGO_ENABLED', $taskOriginalCgo, 'Process')
    [Environment]::SetEnvironmentVariable('GOOS', $taskOriginalGoOS, 'Process')
    [Environment]::SetEnvironmentVariable('GOARCH', $taskOriginalGoArch, 'Process')
    Pop-Location
}
