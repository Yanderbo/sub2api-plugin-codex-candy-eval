param(
    [string]$Output = "dist/sub2api-codex-candy-eval.s2plugin",
    [string]$KeyId = "sub2api-codex-candy-eval-v1",
    [string]$KeyPrefix = "build/keys/publisher",
    [string]$HostVersion = "0.2.27",
    [string[]]$Targets = @("linux-amd64", "linux-arm64", "darwin-arm64", "darwin-amd64", "windows-amd64")
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

Write-Host "==> Running checks and unit tests..."
node --check ui/assets/bridge-v1.js
node --check ui/assets/app.js
go vet ./...
go test ./... -count=1

Write-Host "==> Building s2plugin packager CLI..."
New-Item -ItemType Directory -Force -Path "build/tools", "build/keys", "dist/bin" | Out-Null
go build -o build/tools/s2plugin.exe github.com/feeeei/sub2api-plugin-framework/cmd/s2plugin

if (-not (Test-Path "$KeyPrefix.private")) {
    Write-Host "==> Generating Ed25519 publisher keypair..."
    & build/tools/s2plugin.exe keygen -out $KeyPrefix
}

$runtimeArgs = @()
foreach ($target in $Targets) {
    $parts = $target.Split("-")
    $goos = $parts[0]
    $goarch = $parts[1]
    $ext = if ($goos -eq "windows") { ".exe" } else { "" }
    $binPath = "dist/bin/$target/plugin$ext"
    Write-Host "==> Cross-compiling runtime $target -> $binPath"
    $env:CGO_ENABLED = "0"
    $env:GOOS = $goos
    $env:GOARCH = $goarch
    go build -trimpath -ldflags "-s -w" -o $binPath ./cmd/plugin
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    $runtimeArgs += "-runtime"
    $runtimeArgs += "$target=$binPath"
}

Write-Host "==> Bundling UI into single-file HTML..."
go run ./cmd/bundleui -src ui -out build/ui-dist

Write-Host "==> Packing signed .s2plugin bundle -> $Output"
& build/tools/s2plugin.exe pack `
    -manifest manifest.source.json `
    -ui build/ui-dist `
    -signing-key "$KeyPrefix.private" `
    -key-id $KeyId `
    -output $Output `
    @runtimeArgs

$pubKey = (Get-Content "$KeyPrefix.public" -Raw).Trim()
$hostPlatform = "$(go env GOOS)-$(go env GOARCH)"

Write-Host "==> Verifying package signature and compatibility..."
& build/tools/s2plugin.exe verify `
    -trusted "$KeyId=$pubKey" `
    -host-version $HostVersion `
    -platform $hostPlatform `
    $Output

# 同时产出一份未签名包方便本地开启 allow_unsigned: true 时直接上传测试
$unsignedOutput = "dist/sub2api-codex-candy-eval-unsigned.s2plugin"
& build/tools/s2plugin.exe pack `
    -manifest manifest.source.json `
    -ui build/ui-dist `
    -output $unsignedOutput `
    @runtimeArgs

Write-Host ""
Write-Host "Build succeeded!"
Write-Host "Signed package  : $Output"
Write-Host "Unsigned package: $unsignedOutput"
Write-Host "Publisher Key ID: $KeyId"
Write-Host "Public Key      : $pubKey"
