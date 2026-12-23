#Requires -Version 7.2
<#
.SYNOPSIS
  Comprueba la preparación de un teléfono de laboratorio por USB sin modificarlo.
.DESCRIPTION
  Sin -Inspect solo comprueba la conexión. Con -Inspect consulta versión, permisos
  de APU Familia debug y opcionalmente la suma del APK. Nunca imprime la serie.
  No instala software, no cambia permisos ni lee aplicaciones o eventos de uso.
#>
[CmdletBinding()]
param(
    [string] $AdbPath = 'adb',
    [ValidateRange(1,65535)] [int] $Port = 5037,
    [switch] $Inspect,
    [string] $ApkPath
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$package = 'app.apu.familia.debug'
$summary = [ordered]@{
    Connection = 'Unknown'
    AndroidApi = $null
    DebugVersion = $null
    Package = 'NotChecked'
    LocalSha256 = $null
    InstalledApk = 'NotChecked'
    Approximate = 'Unknown'
    Precise = 'Unknown'
    Notifications = 'Unknown'
    UsageAccess = 'Unknown'
}
if ($ApkPath) {
    $summary.LocalSha256 = (Get-FileHash -LiteralPath $ApkPath -Algorithm SHA256).Hash.ToLowerInvariant()
}

# Capture only the requested command, never relay adb diagnostics or the device inventory.
function Read-ApuAdbResult {
    param([string[]] $Arguments)
    $output = & $AdbPath -P $Port @Arguments 2>$null
    if ($LASTEXITCODE -ne 0) { return '' }
    return ($output -join "`n").Trim()
}

if (-not (Get-Command -Name $AdbPath -CommandType Application,ExternalScript -ErrorAction SilentlyContinue)) {
    $summary.Connection = 'AdbUnavailable'
    return [pscustomobject]$summary
}
$inventory = Read-ApuAdbResult @('devices','-l')
if ($inventory -notmatch 'List of devices attached') {
    $summary.Connection = 'ServerUnavailable'
    return [pscustomobject]$summary
}
$rows = @($inventory -split "`n" | Where-Object { $_ -match '^\S+\s+(?:device|offline|unauthorized|recovery|sideload|bootloader|no permissions)\b' })
if ($rows.Count -ne 1) {
    $summary.Connection = if ($rows.Count) { 'MultipleDevices' } else { 'NoDevice' }
    return [pscustomobject]$summary
}
if ($rows[0] -match '^emulator-') {
    $summary.Connection = 'Emulator'
    return [pscustomobject]$summary
}
if ($rows[0] -notmatch '^\S+\s+device\b') {
    $summary.Connection = if ($rows[0] -match '\sunauthorized\b') { 'Unauthorized' } else { 'NotReady' }
    return [pscustomobject]$summary
}
# Confirm the USB selection matches the inventory. Never print the serial.
if ((Read-ApuAdbResult @('-d','get-serialno')) -cne ($rows[0] -split '\s+',2)[0] -or
    $rows[0] -notmatch '\btransport_id:(\d+)\b') {
    $summary.Connection = 'UsbNotConfirmed'
    return [pscustomobject]$summary
}
$transport = $Matches[1]
$summary.Connection = 'UsbConnected'
if (-not $Inspect) { return [pscustomobject]$summary }

function Read-ApuLabPhone {
    param([string[]] $Arguments)
    return Read-ApuAdbResult (@('-t',$transport,'shell') + $Arguments)
}

if ((Read-ApuLabPhone @('getprop','ro.kernel.qemu')) -eq '1' -or
    (Read-ApuLabPhone @('getprop','ro.boot.qemu')) -eq '1') {
    $summary.Connection = 'Emulator'
    return [pscustomobject]$summary
}
$api = Read-ApuLabPhone @('getprop','ro.build.version.sdk')
if ($api -notmatch '^\d{1,3}$') {
    $summary.Connection = 'ReadFailed'
    return [pscustomobject]$summary
}
$summary.AndroidApi = [int]$api
$current = Read-ApuLabPhone @('am','get-current-user')
if ($current -notmatch '^\d+$') {
    $summary.Package = 'ProfileUnknown'
    return [pscustomobject]$summary
}
$path = Read-ApuLabPhone @('pm','path','--user',$current,$package)
if ($path -notmatch '^package:(/data/app/(?:[a-zA-Z0-9_~=+-]+/)*app\.apu\.familia\.debug-[a-zA-Z0-9_~=+-]+/base\.apk)$') {
    $summary.Package = 'MissingOrUnsupported'
    return [pscustomobject]$summary
}
$baseApk = $Matches[1]
$summary.Package = 'Present'
if ($summary.LocalSha256) {
    $digest = Read-ApuLabPhone @('sha256sum',$baseApk)
    $summary.InstalledApk = if ($digest -notmatch '^([0-9a-f]{64})\s') { 'Unreadable' }
        elseif ($Matches[1] -eq $summary.LocalSha256) { 'Match' } else { 'Different' }
}
$details = Read-ApuLabPhone @('dumpsys','package',$package)
if ((Read-ApuLabPhone @('am','get-current-user')) -ne $current -or
    $details -match "(?m)^\s*User ${current}:[^\r\n]*\binstalled=false\b") {
    $summary.Package = 'ProfileChanged'
    $summary.InstalledApk = 'NotChecked'
    return [pscustomobject]$summary
}
if ($details -match '(?m)^\s*versionName=(\d+\.\d+\.\d+)\s*$') {
    $summary.DebugVersion = $Matches[1]
}
# Do not combine runtime permissions across Android profiles.
if ($details -match "(?ms)^\s*User ${current}:[^\r\n]*\binstalled=true\b.*?(?=^\s*User \d+:|\z)") {
    $profileText = $Matches[0]
    foreach ($entry in @{
        Approximate='ACCESS_COARSE_LOCATION'
        Precise='ACCESS_FINE_LOCATION'
        Notifications='POST_NOTIFICATIONS'
    }.GetEnumerator()) {
        if ($profileText -match ("android\.permission\." + $entry.Value + ': granted=(true|false)')) {
            $summary[$entry.Key] = if ($Matches[1] -eq 'true') { 'Granted' } else { 'Denied' }
        }
    }
}
if ($summary.AndroidApi -lt 33) { $summary.Notifications = 'CheckChannel' }
if ($summary.AndroidApi -lt 28) {
    $summary.UsageAccess = 'Unsupported'
} else {
    $mode = Read-ApuLabPhone @('cmd','appops','get','--user',$current,$package,'GET_USAGE_STATS')
    if ($mode -match '\bGET_USAGE_STATS:\s*(allow|deny|ignore|default)\b') {
        $summary.UsageAccess = if ($Matches[1] -eq 'allow') { 'Allowed' } else { 'NotAllowed' }
    }
}
[pscustomobject]$summary
