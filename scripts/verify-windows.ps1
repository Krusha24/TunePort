param(
    [Parameter(Mandatory)][string]$Directory,
    [Parameter(Mandatory)][string]$Version,
    [switch]$IncludeSource
)
$ErrorActionPreference = 'Stop'
if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw 'Invalid version' }
$prefix = "TunePort-$Version-windows-x64"
$expected = @('TunePort.exe', "$prefix-setup.exe", "$prefix-portable.zip")
if ($IncludeSource) { $expected += "TunePort-$Version-source.zip" }
elseif (Test-Path -LiteralPath (Join-Path $Directory "TunePort-$Version-source.zip")) {
    throw 'Unexpected source ZIP without -IncludeSource'
}
$lines = @(Get-Content -LiteralPath (Join-Path $Directory 'SHA256SUMS.txt'))
if ($lines.Count -ne $expected.Count) { throw 'Unexpected checksum count' }
foreach ($file in $expected) {
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $Directory $file)).Hash
    if ($lines -notcontains "$hash  $file") { throw "Checksum mismatch: $file" }
}
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [IO.Compression.ZipFile]::OpenRead((Resolve-Path (Join-Path $Directory "$prefix-portable.zip")).Path)
try {
    $names = @('TunePort.exe','LICENSE','THIRD_PARTY_NOTICES.txt','PRIVACY.md','START.txt')
    if (Compare-Object $names $zip.Entries.FullName -CaseSensitive) { throw 'Unexpected portable ZIP contents' }
    $stream = $zip.GetEntry('TunePort.exe').Open()
    try {
        $hash = (Get-FileHash -InputStream $stream -Algorithm SHA256).Hash
        if ($lines -notcontains "$hash  TunePort.exe") { throw 'Portable EXE mismatch' }
    } finally { $stream.Dispose() }
} finally { $zip.Dispose() }
Write-Host "Verified $($expected.Count) TunePort $Version files."
