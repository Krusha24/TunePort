param([string]$ISCC = 'ISCC.exe')
$ErrorActionPreference = 'Stop'
Push-Location (Split-Path $PSScriptRoot)
try {
    $version = (Get-Content desktop/frontend/package.json -Raw | ConvertFrom-Json).version
    if ($version -notmatch '^\d+\.\d+\.\d+$') { throw 'Expected a numeric release version' }
    $out = Join-Path $PWD "dist\$version"
    $exe = Join-Path $out 'TunePort.exe'
    $prefix = Join-Path $out "TunePort-$version-windows-x64"
    $setup = "$prefix-setup.exe"
    $zip = "$prefix-portable.zip"
    if ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64') { throw 'Requires Windows x64' }
    $compiler = (Get-Command $ISCC -CommandType Application).Source
    node scripts/notices.mjs
    if ($LASTEXITCODE) { throw 'Notices failed' }
    npm.cmd run build --prefix desktop/frontend
    if ($LASTEXITCODE) { throw 'Frontend failed' }
    go run github.com/tc-hib/go-winres@v0.3.3 make --in desktop/winres.json --arch amd64 --out desktop/icon --product-version $version --file-version "$version.0"
    if ($LASTEXITCODE) { throw 'Resources failed' }
    go build -trimpath -tags 'desktop,production' -ldflags '-H windowsgui -s -w' -o $exe ./desktop
    if ($LASTEXITCODE -or (Get-Item $exe).VersionInfo.ProductVersion -ne $version) { throw 'EXE build failed' }
    & $compiler /Qp "/DBinary=$exe" "/O$out" packaging/windows.iss
    if ($LASTEXITCODE -or !(Test-Path $setup)) { throw 'Installer failed' }
    Compress-Archive -LiteralPath $exe,'LICENSE','THIRD_PARTY_NOTICES.txt','PRIVACY.md','packaging\START.txt' -DestinationPath $zip -Force
    Get-FileHash -Algorithm SHA256 -LiteralPath $exe,$setup,$zip | ForEach-Object {
        '{0}  {1}' -f $_.Hash.ToLowerInvariant(), (Split-Path $_.Path -Leaf)
    } | Set-Content (Join-Path $out 'SHA256SUMS.txt') -Encoding ascii
} finally {
    Pop-Location
}
