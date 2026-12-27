param([Parameter(Mandatory)][string]$Version)

# Reserve the last revision for the final release, above all its candidates.
if ($Version -cnotmatch '\A(?<base>(?:0|[1-9][0-9]{0,4})(?:\.(?:0|[1-9][0-9]{0,4})){2})(?:-rc\.(?<rc>[1-9][0-9]{0,4}))?\z') {
    throw 'Expected X.Y.Z or X.Y.Z-rc.N'
}
$base = $Matches.base
$revisionNumber = 65535
if ($Matches.rc) {
    $revisionNumber = [int]$Matches.rc
    if ($revisionNumber -ge 65535) { throw 'Expected candidate number 1..65534' }
}
foreach ($number in $base.Split('.')) {
    if ([int]$number -gt 65535) { throw 'Windows version field exceeds 65535' }
}
"$base.$revisionNumber"
