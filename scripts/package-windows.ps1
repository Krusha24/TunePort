param([string]$ISCC = 'ISCC.exe', [switch]$IncludeSource)
$ErrorActionPreference = 'Stop'
function Assert-CleanTree {
    $changes = git status --porcelain
    if ($LASTEXITCODE -or $changes) { throw 'Source packaging requires a clean Git checkout' }
}
function Build-Packages {
    $version = (Get-Content desktop/frontend/package.json -Raw | ConvertFrom-Json).version
    $fileVersion = & .\scripts\windows-version.ps1 -Version $version
    $out = Join-Path $PWD "dist\$version"
    $exe = Join-Path $out 'TunePort.exe'
    $prefix = Join-Path $out "TunePort-$version-windows-x64"
    $setup = "$prefix-setup.exe"
    $zip = "$prefix-portable.zip"
    if ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64') { throw 'Requires Windows x64' }
    if ($IncludeSource) {
        Assert-CleanTree
        node scripts/check-public.mjs
        if ($LASTEXITCODE) { throw 'Review source files' }
    }
    node scripts/notices.mjs
    if ($LASTEXITCODE) { throw 'Notices failed' }
    npm.cmd run build --prefix desktop/frontend
    if ($LASTEXITCODE) { throw 'Frontend failed' }
    go run github.com/tc-hib/go-winres@v0.3.3 make --in desktop/winres.json --arch amd64 --out desktop/icon --product-version $version --file-version $fileVersion
    if ($LASTEXITCODE) { throw 'Resources failed' }
    go build -trimpath -tags 'desktop,production' -ldflags '-H windowsgui -s -w' -o $exe ./desktop
    if ($LASTEXITCODE -or (Get-Item $exe).VersionInfo.ProductVersion -ne $version -or
        (Get-Item $exe).VersionInfo.FileVersion -ne $fileVersion) { throw 'EXE build failed' }
    & $compiler /Qp "/DBinary=$exe" "/DReleaseVersion=$version" "/O$out" packaging/windows.iss
    if ($LASTEXITCODE -or !(Test-Path $setup)) { throw 'Installer failed' }
    Compress-Archive -LiteralPath $exe,'LICENSE','THIRD_PARTY_NOTICES.txt','PRIVACY.md','packaging\START.txt' -DestinationPath $zip -Force
    $files = @($exe, $setup, $zip)
    if ($IncludeSource) {
        Assert-CleanTree
        if ((git rev-parse HEAD) -ne $revision) { throw 'Commit changed during build' }
        $source = Join-Path $out "TunePort-$version-source.zip"
        git archive --format=zip "--prefix=TunePort-$version/" "--output=$source" $revision
        if ($LASTEXITCODE) { throw 'Source archive failed' }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $archive = [IO.Compression.ZipFile]::OpenRead($source)
        try {
            $expected = git -c core.quotepath=false ls-tree -r --name-only $revision
            if ($LASTEXITCODE) { throw 'Could not list source files' }
            $paths = $archive.Entries | Where-Object Name | ForEach-Object { $_.FullName }
            if (Compare-Object ($expected | ForEach-Object { "TunePort-$version/$_" }) $paths -CaseSensitive) {
                throw 'Archive does not match the source commit'
            }
        } finally { $archive.Dispose() }
        $files += $source
    }
    Get-FileHash -Algorithm SHA256 -LiteralPath $files | ForEach-Object {
        '{0}  {1}' -f $_.Hash.ToLowerInvariant(), (Split-Path $_.Path -Leaf)
    } | Set-Content (Join-Path $out 'SHA256SUMS.txt') -Encoding ascii
    & .\scripts\verify-windows.ps1 -Directory $out -Version $version -IncludeSource:$IncludeSource
}

# Git status does not report ignored inputs (including Vite public assets).
# Build the binaries and source archive from the same isolated revision.
Push-Location (Split-Path $PSScriptRoot)
try {
    if ((git rev-parse --show-prefix) -or $LASTEXITCODE) { throw 'Run from a TunePort Git checkout' }
    Assert-CleanTree
    $revision = git rev-parse --verify HEAD
    if ($LASTEXITCODE) { throw 'Missing source commit' }
    $compiler = (Get-Command $ISCC -CommandType Application).Source
    $stage = Join-Path ([IO.Path]::GetTempPath()) ("tuneport-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $stage | Out-Null
    try {
        git clone --quiet --no-checkout --no-hardlinks . $stage
        if ($LASTEXITCODE) { throw 'Cannot isolate build inputs' }
        Push-Location $stage
        try {
            git checkout --quiet --detach $revision
            if ($LASTEXITCODE -or (git rev-parse HEAD) -ne $revision) { throw 'Wrong build revision' }
            npm.cmd ci --prefix desktop/frontend --no-audit --no-fund --prefer-offline
            if ($LASTEXITCODE) { throw 'Dependency installation failed' }
            Build-Packages
            $v = (Get-Content desktop/frontend/package.json -Raw | ConvertFrom-Json).version
        } finally { Pop-Location }
        if ((git rev-parse HEAD) -ne $revision) { throw 'Commit changed during build' }
        $dest = Join-Path $PWD "dist\$v"
        if (!$IncludeSource -and (Test-Path -LiteralPath "$dest\TunePort-$v-source.zip")) {
            throw 'Existing source ZIP: use -IncludeSource or move the previous package first'
        }
        New-Item -ItemType Directory -Force -Path $dest | Out-Null
        Get-ChildItem -File -LiteralPath "$stage\dist\$v" | Copy-Item -Destination $dest -Force
        & "$PSScriptRoot\verify-windows.ps1" -Directory $dest -Version $v -IncludeSource:$IncludeSource
    } finally {
        Remove-Item -LiteralPath $stage -Recurse -Force
    }
} finally {
    Pop-Location
}
