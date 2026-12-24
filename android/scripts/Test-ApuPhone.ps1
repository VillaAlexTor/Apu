#Requires -Version 7.2
<#
.SYNOPSIS
  Comprueba la preparación de un teléfono de laboratorio por USB sin modificarlo.
.DESCRIPTION
  Sin -Inspect solo comprueba la conexión. Con -Inspect consulta versión, permisos
  de APU Familia debug o Personal y opcionalmente las sumas de APU y Lectura de prueba.
  Con -CheckDisplay resume las preferencias de pantalla del perfil de laboratorio.
  No imprime la serie, instala software, cambia permisos ni consulta eventos de uso.
#>
[CmdletBinding()]
param(
    [string] $AdbPath = 'adb',
    [ValidateRange(1,65535)] [int] $Port = 5037,
    [switch] $Inspect,
    [switch] $CheckDisplay,
    [ValidateSet('debug', 'personal')] [string] $Variant = 'debug',
    [string] $ApkPath,
    [string] $ReadingApk
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$package = 'app.apu.familia.' + $Variant.ToLowerInvariant()
$summary = [ordered]@{
    Connection = 'Unknown'
    AndroidApi = $null
    DebugVersion = $null
    Package = 'NotChecked'
    LocalSha256 = $null
    InstalledApk = 'NotChecked'
    ReadingApk = 'NotChecked'
    Approximate = 'Unknown'
    Precise = 'Unknown'
    Notifications = 'Unknown'
    UsageAccess = 'Unknown'
    OverlayAccess = 'NotRequested'
}
if ($CheckDisplay) {
    if ($Variant -ne 'personal' -or !$Inspect) { throw 'La pantalla requiere -Variant personal -Inspect.' }
    $summary.NavigationMode = 'Unknown'
    $summary.ThemePreference = 'Unknown'
    $summary.FontPercent = $null
}
if ($ApkPath) {
    $summary.LocalSha256 = (Get-FileHash -LiteralPath $ApkPath -Algorithm SHA256).Hash.ToLowerInvariant()
}
if ($ReadingApk) {
    if ($Variant -ne 'personal' -or !$Inspect) { throw 'Lectura de prueba requiere -Variant personal -Inspect.' }
    $readingDigest = (Get-FileHash -LiteralPath $ReadingApk -Algorithm SHA256).Hash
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
function Get-ApuInstalledApkStatus {
    param([string] $Name, [string] $Expected)
    $path = Read-ApuLabPhone @('pm','path','--user',$current,$Name)
    $pattern = '^package:(/data/app/(?:[a-zA-Z0-9_~=+-]+/)*' + [regex]::Escape($Name) + '-[a-zA-Z0-9_~=+-]+/base\.apk)$'
    if ($path -cnotmatch $pattern) { return 'MissingOrUnsupported' }
    if (!$Expected) { return 'NotChecked' }
    $digest = Read-ApuLabPhone @('sha256sum',$Matches[1])
    if ($digest -notmatch '^([0-9a-f]{64})\s') { return 'Unreadable' }
    if ($Matches[1] -eq $Expected) { return 'Match' }
    return 'Different'
}
$status = Get-ApuInstalledApkStatus $package $summary.LocalSha256
if ($status -eq 'MissingOrUnsupported') {
    $summary.Package = 'MissingOrUnsupported'
    return [pscustomobject]$summary
}
$summary.Package = 'Present'
$summary.InstalledApk = $status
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
    if ($Variant -eq 'personal') { $summary.OverlayAccess = 'Unsupported' }
} else {
    $mode = Read-ApuLabPhone @('cmd','appops','get','--user',$current,$package,'GET_USAGE_STATS')
    if ($mode -match '\bGET_USAGE_STATS:\s*(allow|deny|ignore|default)\b') {
        $summary.UsageAccess = if ($Matches[1] -eq 'allow') { 'Allowed' } else { 'NotAllowed' }
    }
    if ($Variant -eq 'personal') {
        $summary.OverlayAccess = 'Unknown'
        $draw = Read-ApuLabPhone @('cmd','appops','get','--user',$current,$package,'SYSTEM_ALERT_WINDOW')
        if ($draw -match '\bSYSTEM_ALERT_WINDOW:\s*(allow|deny|ignore|default)\b') {
            $summary.OverlayAccess = if ($Matches[1] -eq 'allow') { 'Allowed' } else { 'NotAllowed' }
        }
    }
}
if ($ReadingApk) {
    $summary.ReadingApk = Get-ApuInstalledApkStatus 'app.apu.lab.reading' $readingDigest
}
if ($CheckDisplay) {
    # These are preferences. Android can override them per activity or by schedule.
    $summary.NavigationMode = switch (Read-ApuLabPhone @('settings','--user',$current,'get','secure','navigation_mode')) {
        '0' { 'ThreeButtons' }
        '1' { 'TwoButtons' }
        '2' { 'Gestures' }
        default { 'Unknown' }
    }
    $summary.ThemePreference = switch (Read-ApuLabPhone @('settings','--user',$current,'get','secure','ui_night_mode')) {
        '0' { 'Auto' }
        '1' { 'Light' }
        '2' { 'Dark' }
        '3' { 'Custom' }
        default { 'Unknown' }
    }
    $scale = Read-ApuLabPhone @('settings','--user',$current,'get','system','font_scale')
    if ($scale -match '^[0-9](?:\.[0-9]{1,8})?$') {
        $factor = [decimal]::Parse($scale, [cultureinfo]::InvariantCulture)
        if ($factor -ge 0.5 -and $factor -le 3) { $summary.FontPercent = [int][math]::Round(100 * $factor) }
    }
}
if ((Read-ApuLabPhone @('am','get-current-user')) -ne $current) {
    $summary.Package = 'ProfileChanged'
    $summary.InstalledApk = 'NotChecked'
    $summary.ReadingApk = 'NotChecked'
    $summary.DebugVersion = $null
    if ($CheckDisplay) {
        $summary.NavigationMode = 'Unknown'
        $summary.ThemePreference = 'Unknown'
        $summary.FontPercent = $null
    }
    foreach ($field in 'Approximate','Precise','Notifications','UsageAccess','OverlayAccess') {
        $summary[$field] = 'Unknown'
    }
}
[pscustomobject]$summary
