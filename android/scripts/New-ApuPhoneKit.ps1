#Requires -Version 7.2
<#
.SYNOPSIS
  Empaqueta el APK de laboratorio ya verificado, sin herramientas del SDK ni credenciales.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $ApkPath,
    [Parameter(Mandatory)] [ValidatePattern('^[a-fA-F0-9]{64}$')] [string] $ExpectedSha256,
    [ValidateSet('debug','personal')] [string] $Variant = 'debug',
    [string] $ReadingApk,
    [ValidatePattern('^[a-fA-F0-9]{64}$')] [string] $ReadingSha256,
    [Parameter(Mandatory)] [string] $Destination
)

$ErrorActionPreference = 'Stop'
$apk = Get-Item -LiteralPath $ApkPath
$personal = $Variant -eq 'personal'
$apkName = if ($personal) { 'apu-familia-personal.apk' } else { 'apu-familia-debug.apk' }
if ($apk.Name -notlike "*-$Variant.apk") { throw 'Variante de APK incorrecta.' }
if ($personal) {
    if (-not $ReadingApk -or -not $ReadingSha256) { throw 'Falta la aplicación de lectura.' }
    $reading = Get-Item -LiteralPath $ReadingApk
    if ($reading.Name -notmatch '^(fixture-debug|apu-lectura-[0-9.]+-debug)\.apk$' -or
        (Get-FileHash -LiteralPath $reading.FullName).Hash -ne $ReadingSha256) { throw 'Aplicación de lectura incorrecta.' }
} elseif ($ReadingApk -or $ReadingSha256) { throw 'El paquete de avisos solo admite APU.' }
if ((Get-FileHash -LiteralPath $apk.FullName).Hash -ne $ExpectedSha256) { throw 'La suma del APK no coincide.' }
$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Destination)
if ([IO.Path]::GetExtension($output) -ne '.zip') { throw 'El destino debe ser un ZIP nuevo.' }

# Use an explicit allowlist. Do not collect workspace files or completed lab records.
$lab = Join-Path $PSScriptRoot '..' 'lab'
if ($personal) { $lab = Join-Path $lab 'personal' }
$template = Join-Path $lab 'registro.csv'
$records = @(Import-Csv -LiteralPath $template)
if ($records.Count -eq 0) { throw 'Falta la plantilla de pruebas.' }
$blank = foreach ($row in $records) {
    foreach ($field in $row.PSObject.Properties) {
        if ($field.Name -ne 'Caso') { $field.Value = '' }
    }
    $row.Resultado = 'Pendiente'
    $row
}
$files = [ordered]@{
    $apkName = $apk.FullName
    'Test-ApuPhone.ps1' = Join-Path $PSScriptRoot 'Test-ApuPhone.ps1'
    'LEEME.md' = Join-Path $lab 'LEEME.md'
}
if ($personal) { $files['lectura-prueba.apk'] = $reading.FullName }
$zip = [IO.Compression.ZipFile]::Open($output, [IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($entry in $files.GetEnumerator()) {
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $entry.Value, $entry.Key)
    }
    $csv = [IO.StreamWriter]::new($zip.CreateEntry('registro.csv').Open(), [Text.UTF8Encoding]::new($true))
    try { $csv.WriteLine(($blank | ConvertTo-Csv) -join "`r`n") } finally { $csv.Dispose() }
    $sums = [IO.StreamWriter]::new($zip.CreateEntry('SHA256SUMS.txt').Open())
    try {
        $sums.WriteLine("$($ExpectedSha256.ToLowerInvariant())  $apkName")
        if ($personal) { $sums.WriteLine("$($ReadingSha256.ToLowerInvariant())  lectura-prueba.apk") }
    } finally { $sums.Dispose() }
} finally {
    $zip.Dispose()
}
$zip = [IO.Compression.ZipFile]::OpenRead($output)
try {
    $content = $zip.GetEntry($apkName).Open()
    try {
        if ((Get-FileHash -InputStream $content).Hash -ne $ExpectedSha256) { throw 'Error al verificar el APK empaquetado.' }
    } finally { $content.Dispose() }
    if ($personal) {
        $stream = $zip.GetEntry('lectura-prueba.apk').Open()
        try {
            if ((Get-FileHash -InputStream $stream).Hash -ne $ReadingSha256) { throw 'Error al verificar el APK de lectura.' }
        } finally { $stream.Dispose() }
    }
} finally {
    $zip.Dispose()
}
Get-FileHash -LiteralPath $output
