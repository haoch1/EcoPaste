#requires -Version 7.3
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true

function Test-EcoPasteBinary([string]$Path, [int]$Machine) {
    $file = Get-Item -LiteralPath $Path
    $reader = [IO.BinaryReader]::new($file.OpenRead())
    try {
        $reader.BaseStream.Position = 0x3c
        $pe = $reader.ReadUInt32()
        $reader.BaseStream.Position = $pe
        if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne $Machine) {
            throw "Windows 可执行文件架构不匹配 $Path"
        }
        # PE 标头 24 字节，Optional Header 的 Subsystem 位于偏移 68。
        $reader.BaseStream.Position = $pe + 24 + 68
        if ($reader.ReadUInt16() -ne 2) { throw "程序仍使用控制台子系统 $Path" }
    } finally {
        $reader.Dispose()
    }
    if ($file.VersionInfo.FileDescription -ne 'EcoPaste 桌面剪贴板') {
        throw "程序缺少中文版本信息 $Path"
    }
    Get-FileHash -LiteralPath $Path -Algorithm SHA256
}

if (-not $IsWindows) { throw '请在 Windows 上执行打包脚本。' }
Push-Location (Join-Path $PSScriptRoot '..')
$oldArch, $oldCgo, $oldOS = $env:GOARCH, $env:CGO_ENABLED, $env:GOOS
try {
    $env:GOOS = 'windows'
    $env:CGO_ENABLED = '0'
    $env:GOARCH = go env GOHOSTARCH
    go run github.com/tc-hib/go-winres@v0.3.3 make --in scripts/winres.json --arch 'amd64,arm64' --out cmd/ecopaste/rsrc

    $core = 'github.com/nsgo-dev/nsgo/core'
    $flags = "-s -w -H=windowsgui -X $core.appID=com.haoch1.ecopaste -X $core.appName=EcoPaste -X $core.appVersion=2.0.0-dev -X $core.appRelease=1"
    foreach ($arch in 'amd64', 'arm64') {
        $env:GOARCH = $arch
        $platform = if ($arch -eq 'amd64') { 'x64' } else { 'arm64' }
        $exe = "dist/$platform/EcoPaste.exe"
        go build -mod=readonly -trimpath -ldflags $flags -o $exe ./cmd/ecopaste
        Test-EcoPasteBinary $exe (@{ amd64 = 0x8664; arm64 = 0xaa64 }[$arch])
    }
    if ($env:GITHUB_ACTIONS -eq 'true' -and $env:RUNNER_ENVIRONMENT -eq 'github-hosted' -and
        $env:RUNNER_OS -eq 'Windows' -and $env:RUNNER_ARCH -eq 'X64') {
        $env:GOARCH = 'amd64'
        $previous = $env:ECOPASTE_TEST_BINARY
        try {
            $env:ECOPASTE_TEST_BINARY = '1'
            go test -v -count=1 -timeout=60s -run '^TestPackagedWindows$' ./cmd/ecopaste
        } finally {
            $env:ECOPASTE_TEST_BINARY = $previous
        }
    }
} finally {
    $env:GOARCH, $env:CGO_ENABLED, $env:GOOS = $oldArch, $oldCgo, $oldOS
    Pop-Location
}
