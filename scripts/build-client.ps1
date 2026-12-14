#Requires -Version 5.1
# 在 Windows 上运行 .\scripts\build-client.ps1。只使用本机 Go 工具链和已缓存的依赖。
[CmdletBinding()]
param(
    [ValidateNotNullOrEmpty()]
    [string]$Version
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

# 只识别当前提交上的正式标签，不用最近的旧标签或分支名冒充发布版。
function Resolve-QuotaClientVersion([string]$Project, [string]$Requested) {
    $part = '(?:0|[1-9][0-9]{0,4})'
    $pattern = "\A$part(?:\.$part){1,3}\z"
    if (!$Requested) {
        if (!(Test-Path -LiteralPath (Join-Path $Project '.git')) -or
            !(Get-Command git -CommandType Application -ErrorAction SilentlyContinue)) {
            return 'dev'
        }
        $tags = @(git -C $Project tag --points-at HEAD --list 'v[0-9]*')
        if ($LASTEXITCODE -ne 0) { throw '无法读取 Git 标签，请明确指定 -Version。' }
        $stable = @($tags | Where-Object { $_.Substring(1) -cmatch $pattern })
        if (!$stable.Count) { return 'dev' }
        if ($stable.Count -ne 1) { throw '当前提交有多个正式版本标签，请明确指定 -Version。' }
        $Requested = $stable[0].Substring(1)
    }
    if ($Requested -cnotmatch $pattern) {
        throw '版本须为 2 至 4 段十进制数字，不带 v、前导零或预发布后缀，例如 -Version 0.1.1。'
    }
    foreach ($field in $Requested.Split('.')) {
        if ([int]$field -gt 65535) { throw '每段版本号须在 0 至 65535 之间。' }
    }
    return $Requested
}

function New-QuotaClientIcon([string]$Path) {
    Add-Type -AssemblyName System.Drawing
    $sizes = @(16, 20, 24, 32, 40, 48, 64, 96, 128, 256)
    $frames = [Collections.Generic.List[byte[]]]::new()
    $outline = [Drawing.Drawing2D.GraphicsPath]::new()
    $teal = [Drawing.SolidBrush]::new([Drawing.ColorTranslator]::FromHtml('#087E71'))
    $mint = [Drawing.SolidBrush]::new([Drawing.ColorTranslator]::FromHtml('#88F2CB'))
    $pen = [Drawing.Pen]::new([Drawing.Color]::White, 2.6)
    try {
        # 以主界面的 36 × 36 标志为画板，每个尺寸单独光栅化。
        $outline.AddArc(0, 0, 20, 20, 180, 90)
        $outline.AddArc(16, 0, 20, 20, 270, 90)
        $outline.AddArc(16, 16, 20, 20, 0, 90)
        $outline.AddArc(0, 16, 20, 20, 90, 90)
        $outline.CloseFigure()
        $pen.StartCap = $pen.EndCap = [Drawing.Drawing2D.LineCap]::Round
        $pen.LineJoin = [Drawing.Drawing2D.LineJoin]::Round
        $points = [Drawing.PointF[]]@(
            [Drawing.PointF]::new(6, 19), [Drawing.PointF]::new(11, 19),
            [Drawing.PointF]::new(15, 10), [Drawing.PointF]::new(21, 26),
            [Drawing.PointF]::new(25, 17), [Drawing.PointF]::new(30, 17)
        )
        foreach ($size in $sizes) {
            $bitmap = [Drawing.Bitmap]::new($size, $size)
            $graphics = [Drawing.Graphics]::FromImage($bitmap)
            $frame = [IO.MemoryStream]::new()
            try {
                $graphics.SmoothingMode = [Drawing.Drawing2D.SmoothingMode]::AntiAlias
                $graphics.PixelOffsetMode = [Drawing.Drawing2D.PixelOffsetMode]::HighQuality
                $graphics.ScaleTransform(($size / 36.0), ($size / 36.0))
                $graphics.FillPath($teal, $outline)
                $graphics.DrawLines($pen, $points)
                $graphics.FillEllipse($mint, [single]23.8, [single]6.8, [single]4.4, [single]4.4)
                $bitmap.Save($frame, [Drawing.Imaging.ImageFormat]::Png)
                $frames.Add($frame.ToArray())
            } finally {
                $frame.Dispose()
                $graphics.Dispose()
                $bitmap.Dispose()
            }
        }
    } finally {
        $pen.Dispose()
        $mint.Dispose()
        $teal.Dispose()
        $outline.Dispose()
    }

    # ICO 的目录项宽高字段为一字节，0 代表 256。
    $writer = [IO.BinaryWriter]::new([IO.File]::Open($Path, [IO.FileMode]::CreateNew))
    try {
        $writer.Write([uint16]0)
        $writer.Write([uint16]1)
        $writer.Write([uint16]$sizes.Count)
        $offset = 6 + 16 * $sizes.Count
        for ($i = 0; $i -lt $sizes.Count; $i++) {
            $side = [byte]($sizes[$i] -band 255)
            $writer.Write([byte[]]@($side, $side, 0, 0))
            $writer.Write([uint16]1)
            $writer.Write([uint16]32)
            $writer.Write([uint32]$frames[$i].Length)
            $writer.Write([uint32]$offset)
            $offset += $frames[$i].Length
        }
        foreach ($png in $frames) { $writer.Write($png) }
    } finally { $writer.Dispose() }
}

function New-QuotaClientResource([string]$Directory, [string]$Compiler, [string]$Label, [string]$Numbers) {
    New-QuotaClientIcon (Join-Path $Directory 'client.ico')
    $resource = @"
1 ICON "client.ico"
1 VERSIONINFO
FILEVERSION $Numbers
PRODUCTVERSION $Numbers
FILEOS 0x40004
FILETYPE 1
BEGIN
    BLOCK "StringFileInfo"
    BEGIN
        BLOCK "080404B0"
        BEGIN
            VALUE "FileDescription", "CPA 额度助手"
            VALUE "FileVersion", "$Label"
            VALUE "ProductName", "CPA 额度助手"
            VALUE "ProductVersion", "$Label"
            VALUE "OriginalFilename", "cpa-quota-client.exe"
        END
    END
    BLOCK "VarFileInfo"
    BEGIN
        VALUE "Translation", 0x0804, 1200
    END
END
"@
    [IO.File]::WriteAllText((Join-Path $Directory 'client.rc'), $resource, [Text.UTF8Encoding]::new($false))
    Push-Location -LiteralPath $Directory
    try {
        & $Compiler --target=pe-x86-64 --codepage=65001 -O coff -i client.rc -o client.syso
        if ($LASTEXITCODE -ne 0) { throw '编译 Windows 图标及版本资源失败。' }
    } finally { Pop-Location }
}

function New-QuotaClientZip([string]$Path, [Collections.IDictionary]$Files) {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [IO.Compression.ZipFile]::Open($Path, [IO.Compression.ZipArchiveMode]::Create)
    try {
        # 只打包固定清单，保持文件顺序和时间戳稳定，不扫描历史输出目录。
        foreach ($name in $Files.Keys) {
            $entry = $zip.CreateEntry($name, [IO.Compression.CompressionLevel]::Optimal)
            $entry.LastWriteTime = [DateTimeOffset]::new(2000, 1, 1, 0, 0, 0, [TimeSpan]::Zero)
            $source = [IO.File]::OpenRead($Files[$name])
            try {
                $stream = $entry.Open()
                try { $source.CopyTo($stream) } finally { $stream.Dispose() }
            } finally { $source.Dispose() }
        }
    } finally { $zip.Dispose() }
}

function Write-QuotaClientChecksum([string]$ZipPath, [string]$Path) {
    $name = [IO.Path]::GetFileName($ZipPath)
    # 校验文件与 ZIP 并列，供手动核对。客户端更新另以 GitHub Release 资产摘要为准。
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $ZipPath).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText($Path, "$hash  $name`n", [Text.Encoding]::ASCII)
}

function Confirm-QuotaClientDirectory([string]$Path) {
    $dir = [IO.Directory]::CreateDirectory($Path)
    if ($dir.Attributes -band [IO.FileAttributes]::ReparsePoint) {
        throw "输出目录不能是链接或联接点 $Path"
    }
}

function Copy-QuotaClientFile([string]$Source, [string]$Destination) {
    if ([IO.File]::Exists($Destination)) {
        if ([IO.File]::GetAttributes($Destination) -band [IO.FileAttributes]::ReparsePoint) {
            throw "拒绝覆盖链接 $Destination"
        }
        if ((Get-FileHash -LiteralPath $Source).Hash -eq (Get-FileHash -LiteralPath $Destination).Hash) {
            return
        }
    }
    # 只复制数据，不将 Go 模块缓存的只读属性带入便携包。
    $reader = [IO.File]::OpenRead($Source)
    try {
        $writer = [IO.File]::Create($Destination)
        try { $reader.CopyTo($writer) } finally { $writer.Dispose() }
    } finally { $reader.Dispose() }
}

$project = Split-Path -Parent $PSScriptRoot
$Version = Resolve-QuotaClientVersion $project $Version
$numbers = '0,0,0,0'
$windres = Get-Command 'windres.exe' -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if ($Version -eq 'dev') {
    Write-Warning '没有指定版本或当前提交没有正式标签，生成开发版。此包不支持检查更新，请勿发布。'
} else {
    if (!$windres) { throw '发布版必须使用 MinGW windres.exe 嵌入版本资源，请先将其加入 PATH。' }
    $numbers = ($Version.Split('.') + @('0', '0'))[0..3] -join ','
}
$build = Join-Path $project 'build'
$bundle = 'cpa-quota-client-windows-amd64'
$outputDir = Join-Path $build $bundle
$zipPath = Join-Path $build "$bundle.zip"
$sumsPath = Join-Path $build 'SHA256SUMS.txt'
$stage = Join-Path $build ('client-stage-' + [Guid]::NewGuid().ToString('N'))
$exe = Join-Path $stage 'cpa-quota-client.exe'
$tempZip = Join-Path $stage "$bundle.zip"
$tempSums = Join-Path $stage 'SHA256SUMS.txt'
$syso = Join-Path $project 'cmd\cpa-quota-client\quota_icon_windows_amd64.syso'
$offline = @{
    GOOS = 'windows'; GOARCH = 'amd64'; GOAMD64 = 'v1'; CGO_ENABLED = '0'
    GOTOOLCHAIN = 'local'; GOPROXY = 'off'; GONOPROXY = 'none'; GOWORK = 'off'
}
$saved = @{}
$encoding = [Console]::OutputEncoding
Confirm-QuotaClientDirectory $build
[void](New-Item -ItemType Directory -Path $stage)
Push-Location -LiteralPath $project
try {
    [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
    foreach ($name in $offline.Keys) {
        $saved[$name] = [Environment]::GetEnvironmentVariable($name)
        [Environment]::SetEnvironmentVariable($name, $offline[$name])
    }
    $goRoot = go env GOROOT
    if ($LASTEXITCODE -ne 0 -or !$goRoot) { throw '未找到可用的 Go 工具链。' }
    $sys = go list -mod=readonly -m -f '{{.Dir}}' golang.org/x/sys
    if ($LASTEXITCODE -ne 0 -or !$sys) { throw '本机缺少 golang.org/x/sys 依赖，请先准备 Go 模块缓存。' }
    $createdResource = $false
    try {
        if ($windres) {
            New-QuotaClientResource $stage $windres.Source $Version $numbers
            # Go 打包 .syso 时按真实路径打开。仅创建新的临时文件，不替换项目原有资源。
            [IO.File]::Copy((Join-Path $stage 'client.syso'), $syso, $false)
            $createdResource = $true
        } else {
            Write-Warning '未找到 windres.exe，生成的程序将使用系统默认图标。'
        }
        $ldflags = "-s -w -H=windowsgui -buildid= -X main.currentBuildVersion=$Version"
        go build -mod=readonly -trimpath -buildvcs=false -ldflags $ldflags -o $exe ./cmd/cpa-quota-client
        if ($LASTEXITCODE -ne 0) { throw '构建 Windows 客户端失败。' }
    } finally {
        if ($createdResource) { [IO.File]::Delete($syso) }
    }
    if ($Version -ne 'dev') {
        # 直接读取刚生成的 PE，不执行 EXE。防止图标编译成功但版本资源未链接。
        $info = [Diagnostics.FileVersionInfo]::GetVersionInfo($exe)
        $fileNumbers = @($info.FileMajorPart, $info.FileMinorPart, $info.FileBuildPart, $info.FilePrivatePart) -join ','
        $productNumbers = @($info.ProductMajorPart, $info.ProductMinorPart, $info.ProductBuildPart, $info.ProductPrivatePart) -join ','
        if ($info.FileVersion -cne $Version -or $info.ProductVersion -cne $Version -or
            $fileNumbers -ne $numbers -or $productNumbers -ne $numbers) {
            throw 'EXE 的文件版本或产品版本与构建版本不符，未打包。'
        }
    }
    $files = [ordered]@{
        'cpa-quota-client.exe' = $exe
        'LICENSE' = Join-Path $project 'LICENSE'
        'licenses/go/LICENSE' = Join-Path $goRoot 'LICENSE'
        'licenses/golang.org/x/sys/LICENSE' = Join-Path $sys 'LICENSE'
        'docs/client-quota.md' = Join-Path $project 'docs\client-quota.md'
        'docs/client-prices.md' = Join-Path $project 'docs\client-prices.md'
    }
    New-QuotaClientZip $tempZip $files
    Write-QuotaClientChecksum $tempZip $tempSums
    Confirm-QuotaClientDirectory $outputDir
    foreach ($dir in 'licenses', 'licenses/go', 'licenses/golang.org', 'licenses/golang.org/x', 'licenses/golang.org/x/sys', 'docs') {
        Confirm-QuotaClientDirectory (Join-Path $outputDir $dir)
    }
    foreach ($name in $files.Keys) {
        Copy-QuotaClientFile $files[$name] (Join-Path $outputDir $name)
    }
    Copy-QuotaClientFile $tempZip $zipPath
    Copy-QuotaClientFile $tempSums $sumsPath
    Write-Host "已构建 CPA 额度助手 $Version  $outputDir"
    Write-Host "便携包 $zipPath"
    Write-Host "校验文件 $sumsPath"
} finally {
    Pop-Location
    foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name]) }
    [Console]::OutputEncoding = $encoding
    foreach ($name in 'client.ico', 'client.rc', 'client.syso', 'cpa-quota-client.exe', "$bundle.zip", 'SHA256SUMS.txt') {
        [IO.File]::Delete((Join-Path $stage $name))
    }
    [IO.Directory]::Delete($stage)
}
