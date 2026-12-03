# Prints the CHANGELOG.md section of one version, for its GitHub release.
#   ./scripts/release-notes.ps1 -Version v0.1.8 [-Out notes.md]
# Fails when the section is missing or empty, so a release can't go out
# without notes.
param(
    [Parameter(Mandatory)][string]$Version,
    [string]$Out,
    [string]$Changelog = (Join-Path (Split-Path -Parent $PSScriptRoot) "CHANGELOG.md")
)
$ErrorActionPreference = "Stop"
$v = $Version.TrimStart("v")
$lines = Get-Content -LiteralPath $Changelog -Encoding utf8
$start = -1
for ($i = 0; $i -lt $lines.Count; $i++) {
    if ($lines[$i] -match "^## \[$([regex]::Escape($v))\]") { $start = $i + 1; break }
}
if ($start -lt 0) { Write-Error "CHANGELOG.md has no section for $v (a '## [$v] - <date>' heading)"; exit 1 }
$end = $lines.Count
for ($i = $start; $i -lt $lines.Count; $i++) {
    if ($lines[$i] -match "^## \[" -or $lines[$i] -match "^\[[^\]]+\]: ") { $end = $i; break }
}
# GitHub release pages break lines where the file does, so join each
# entry's wrapped (indented) lines back onto it.
$joined = [Collections.Generic.List[string]]::new()
foreach ($l in $lines[$start..($end - 1)]) {
    if ($l -match '^\s{2,}\S' -and $joined.Count -and $joined[$joined.Count - 1].Trim()) {
        $joined[$joined.Count - 1] += " " + $l.Trim()
    } else { $joined.Add($l) }
}
$body = ($joined -join "`n").Trim()
if (-not $body) { Write-Error "CHANGELOG.md's section for $v is empty"; exit 1 }
$body += "`n`n**Full changelog:** [CHANGELOG.md](https://github.com/raditzfarhan/laman/blob/main/CHANGELOG.md)`n"
if ($Out) { [IO.File]::WriteAllText($Out, $body, [Text.UTF8Encoding]::new($false)) } else { $body }
