param(
    [string]$Version = '0.7.2-dev',
    [string]$SebSource,
    [string]$GoPath,
    [string]$VCRedistPath,
    [string]$MSBuildPath = 'C:\Program Files (x86)\Microsoft Visual Studio\2019\Professional\MSBuild\Current\Bin\MSBuild.exe'
)
$ErrorActionPreference = 'Stop'
if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$') { throw '客户端版本必须为完整版本号，例如0.7.0或0.7.0-dev。' }
$taskRoot = Split-Path -Parent $PSScriptRoot
$taskPublicKey = (Get-Content -LiteralPath (Join-Path $taskRoot 'server\internal\license\public-key.txt') -Raw).Trim()
if ($taskPublicKey -notmatch '^[a-f0-9]{64}$') { throw '发行公钥无效，请先准备授权密钥。' }
if (!$SebSource) { $SebSource = Join-Path $env:LOCALAPPDATA 'QuizLock\dependencies\seb-v3.10.3' }
if (!$GoPath) { $GoPath = Join-Path $env:LOCALAPPDATA 'QuizLock\tools\go1.27.3\go\bin\go.exe' }
if (!$VCRedistPath) { $VCRedistPath = Join-Path $env:LOCALAPPDATA 'QuizLock\tools\vc-redist-x64\vc_redist.x64.exe' }
$taskVCRedistHash = '843068991DAAA1F73AD9F6239BCE4D0F6A07A51F18C37EA2A867E9BECA71295C'
if (!(Test-Path -LiteralPath $VCRedistPath -PathType Leaf) -or (Get-FileHash -LiteralPath $VCRedistPath -Algorithm SHA256).Hash -ne $taskVCRedistHash) { throw '缺少固定版本的 VC++ x64 离线运行库，或其 SHA-256 不匹配；请按构建环境记录准备。' }
$taskVCRedistSignature = Get-AuthenticodeSignature -LiteralPath $VCRedistPath
if ($taskVCRedistSignature.Status -ne 'Valid' -or $taskVCRedistSignature.SignerCertificate.Subject -notlike '*O=Microsoft Corporation*') { throw 'VC++ x64 离线运行库的微软签名无效。' }
$taskReferenceRoot = Join-Path $env:LOCALAPPDATA 'QuizLock\tools\net48-reference-1.0.3\build'
$taskExpectedCommit = 'ebe28a2553894a5f67d8c69175679f4ca832f73b'
$taskCommit = & git -C $SebSource rev-parse 'v3.10.3^{commit}'
if ($LASTEXITCODE -ne 0 -or $taskCommit -ne $taskExpectedCommit) { throw 'SEB 源码不是固定的 v3.10.3 提交。' }
$taskBuildRoot = Join-Path $taskRoot ('output\client-build\' + [guid]::NewGuid().ToString('N'))
$taskSource = Join-Path $taskBuildRoot 'source'
New-Item -ItemType Directory -Path $taskSource -Force | Out-Null
$taskArchive = Join-Path $taskBuildRoot 'seb-source.zip'
& git -C $SebSource archive --format=zip -o $taskArchive $taskExpectedCommit
if ($LASTEXITCODE -ne 0) { throw '提取固定 SEB 源码失败。' }
Expand-Archive -LiteralPath $taskArchive -DestinationPath $taskSource
[IO.File]::WriteAllText((Join-Path $taskSource '.quizlock-build-source'), $taskExpectedCommit)
New-Item -ItemType Junction -Path (Join-Path $taskSource 'packages') -Target (Join-Path $SebSource 'packages') | Out-Null
& python (Join-Path $PSScriptRoot 'patch-seb.py') --source $taskSource --project $taskRoot
if ($LASTEXITCODE -ne 0) { throw 'SEB 离线客户端接入失败。' }

function Build-QuizProject([string]$taskProject) {
    & $MSBuildPath $taskProject /restore /t:Build /m /v:minimal /nologo /p:Configuration=Release /p:Platform=x64 "/p:TargetFrameworkRootPath=$taskReferenceRoot" "/p:SebBuildRoot=$taskSource" "/p:SolutionDir=$taskSource/"
    if ($LASTEXITCODE -ne 0) { throw "构建失败：$taskProject" }
}
Build-QuizProject (Join-Path $taskSource 'SafeExamBrowser.Communication.Contracts\SafeExamBrowser.Communication.Contracts.csproj')
Build-QuizProject (Join-Path $taskRoot 'client\QuizLock.Windows\QuizLock.Windows.csproj')
Build-QuizProject (Join-Path $taskSource 'SafeExamBrowser.Service\SafeExamBrowser.Service.csproj')
Build-QuizProject (Join-Path $taskSource 'SafeExamBrowser.Browser\SafeExamBrowser.Browser.csproj')
Build-QuizProject (Join-Path $taskSource 'SafeExamBrowser.Client\SafeExamBrowser.Client.csproj')
Build-QuizProject (Join-Path $taskSource 'SafeExamBrowser.Runtime\SafeExamBrowser.Runtime.csproj')
Build-QuizProject (Join-Path $taskRoot 'client\QuizLock.Agent\QuizLock.Agent.csproj')
Build-QuizProject (Join-Path $taskRoot 'client\QuizLock.Windows.Tests\QuizLock.Windows.Tests.csproj')
& (Join-Path $taskRoot 'client\QuizLock.Windows.Tests\bin\x64\Release\QuizLock.Windows.Tests.exe')
if ($LASTEXITCODE -ne 0) { throw 'Windows 身份与配置映射验证失败。' }

$taskPackage = Join-Path $taskBuildRoot 'package\QuizLock'
foreach ($taskPart in @('Service','Runtime','Agent','Engine','Prerequisites')) { New-Item -ItemType Directory -Path (Join-Path $taskPackage $taskPart) -Force | Out-Null }
Copy-Item -LiteralPath $VCRedistPath -Destination (Join-Path $taskPackage 'Prerequisites\vc_redist.x64.exe')
Copy-Item -Path (Join-Path $taskSource 'SafeExamBrowser.Service\bin\x64\Release\*') -Destination (Join-Path $taskPackage 'Service') -Recurse -Force
Copy-Item -Path (Join-Path $taskSource 'SafeExamBrowser.Runtime\bin\x64\Release\*') -Destination (Join-Path $taskPackage 'Runtime') -Recurse -Force
Copy-Item -Path (Join-Path $taskRoot 'client\QuizLock.Agent\bin\x64\Release\*') -Destination (Join-Path $taskPackage 'Agent') -Recurse -Force
$taskPreviousCgo = $env:CGO_ENABLED
$taskPreviousGoOS = $env:GOOS
$taskPreviousGoArch = $env:GOARCH
Push-Location (Join-Path $taskRoot 'server')
try {
    $env:CGO_ENABLED = '0'; $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
    & $GoPath build -trimpath -ldflags "-s -w -X main.version=$Version" -o (Join-Path $taskPackage 'Engine\quizlock-client.exe') './cmd/quizlock-client'
    if ($LASTEXITCODE -ne 0) { throw '构建本地离线引擎失败。' }
} finally {
    Pop-Location
    [Environment]::SetEnvironmentVariable('CGO_ENABLED',$taskPreviousCgo,'Process')
    [Environment]::SetEnvironmentVariable('GOOS',$taskPreviousGoOS,'Process')
    [Environment]::SetEnvironmentVariable('GOARCH',$taskPreviousGoArch,'Process')
}
Copy-Item -LiteralPath (Join-Path $SebSource 'LICENSE.txt') -Destination (Join-Path $taskPackage 'SEB-LICENSE.txt')
$taskLicenses = Join-Path $taskPackage 'Licenses'
New-Item -ItemType Directory -Path $taskLicenses -Force | Out-Null
foreach ($taskDependency in (Get-ChildItem -LiteralPath (Join-Path $SebSource 'packages') -Directory)) {
    $taskNotices = @(Get-ChildItem -LiteralPath $taskDependency.FullName -File | Where-Object { $_.Name -match '^(LICENSE(?:\..*)?|COPYING(?:\..*)?|NOTICE(?:\..*)?|THIRD-PARTY-NOTICES(?:\..*)?|dotnet_library_license\.txt)$' -or $_.Extension -eq '.nuspec' })
    if ($taskNotices.Count -eq 0) { continue }
    $taskLicenseTarget = Join-Path $taskLicenses ('NuGet\' + $taskDependency.Name)
    New-Item -ItemType Directory -Path $taskLicenseTarget -Force | Out-Null
    $taskNotices | ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination $taskLicenseTarget }
}
Push-Location (Join-Path $taskRoot 'server')
try {
    $taskModules = & $GoPath list -m -f '{{.Path}}|{{.Version}}|{{.Dir}}' all
    if ($LASTEXITCODE -ne 0) { throw '读取 Go 依赖许可证路径失败。' }
    foreach ($taskModule in $taskModules) {
        $taskFields = $taskModule.Split('|')
        if (!$taskFields[1] -or !$taskFields[2]) { continue }
        $taskNotices = @(Get-ChildItem -LiteralPath $taskFields[2] -File | Where-Object { $_.Name -match '^(LICENSE(?:[-.].*)?|COPYING(?:\..*)?|NOTICE(?:\..*)?)$' })
        if ($taskNotices.Count -eq 0) { continue }
        $taskLicenseTarget = Join-Path $taskLicenses ('Go\' + $taskFields[0] + '@' + $taskFields[1])
        New-Item -ItemType Directory -Path $taskLicenseTarget -Force | Out-Null
        $taskNotices | ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination $taskLicenseTarget }
    }
} finally { Pop-Location }
Copy-Item -LiteralPath (Join-Path $taskRoot 'server\internal\web\static\katex\LICENSE') -Destination (Join-Path $taskLicenses 'KaTeX-LICENSE.txt')
$taskSourceDelivery = Join-Path $taskPackage 'Source'
New-Item -ItemType Directory -Path (Join-Path $taskSourceDelivery 'scripts') -Force | Out-Null
Copy-Item -LiteralPath $taskArchive -Destination (Join-Path $taskSourceDelivery 'SEB-v3.10.3-source.zip')
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'patch-seb.py') -Destination (Join-Path $taskSourceDelivery 'scripts\patch-seb.py')
foreach ($taskFile in (Get-ChildItem -LiteralPath (Join-Path $taskRoot 'client') -Recurse -File | Where-Object { $_.FullName -notmatch '[\\/](bin|obj)[\\/]' -and $_.Extension -in @('.cs','.csproj','.md') })) {
    $taskRelative = $taskFile.FullName.Substring($taskRoot.Length + 1)
    $taskSourceTarget = Join-Path $taskSourceDelivery $taskRelative
    New-Item -ItemType Directory -Path (Split-Path -Parent $taskSourceTarget) -Force | Out-Null
    Copy-Item -LiteralPath $taskFile.FullName -Destination $taskSourceTarget
}
foreach ($taskFile in @('install-client.ps1','configure-client.ps1','uninstall-client.ps1')) { Copy-Item -LiteralPath (Join-Path $PSScriptRoot $taskFile) -Destination $taskPackage }
Copy-Item -LiteralPath (Join-Path $taskRoot 'docs\offline-client.md') -Destination (Join-Path $taskPackage '使用说明.md')
Copy-Item -LiteralPath (Join-Path $taskRoot 'docs\licensing-setup.md') -Destination (Join-Path $taskPackage '授权部署说明.md')
Copy-Item -LiteralPath (Join-Path $taskRoot 'server\internal\starter\review.md') -Destination (Join-Path $taskPackage '初始题库核对.md')
Copy-Item -LiteralPath (Join-Path $taskRoot 'docs\client-updates.md') -Destination (Join-Path $taskPackage '版本更新说明.md')
$taskVersionInfo = @{version=$Version;platform='windows-amd64';packageFormat=1} | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $taskPackage 'version.json'), $taskVersionInfo, (New-Object Text.UTF8Encoding($false)))
$taskOutputRoot = Join-Path $taskRoot 'output\client'
New-Item -ItemType Directory -Path $taskOutputRoot -Force | Out-Null
$taskZip = Join-Path $taskOutputRoot "quizlock-windows-x64-$Version.zip"
Add-Type -AssemblyName System.IO.Compression.FileSystem
$taskZipTemporary = Join-Path $taskOutputRoot ('.quizlock-' + [guid]::NewGuid().ToString('N') + '.zip')
$taskZipArchive = [IO.Compression.ZipFile]::Open($taskZipTemporary, [IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($taskFile in (Get-ChildItem -LiteralPath $taskPackage -Recurse -File | Sort-Object FullName)) {
        $taskEntry = 'QuizLock/' + $taskFile.FullName.Substring($taskPackage.Length + 1).Replace('\','/')
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($taskZipArchive, $taskFile.FullName, $taskEntry, [IO.Compression.CompressionLevel]::Optimal)
    }
} finally { $taskZipArchive.Dispose() }
Move-Item -LiteralPath $taskZipTemporary -Destination $taskZip -Force
& (Join-Path $taskPackage 'Engine\quizlock-client.exe') verify-package --package $taskZip
if ($LASTEXITCODE -ne 0) { throw '客户端安装包校验失败，不可发布。' }
Get-FileHash -LiteralPath $taskZip -Algorithm SHA256 | Select-Object Path,Hash
