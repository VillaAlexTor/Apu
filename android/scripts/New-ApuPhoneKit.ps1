#Requires -Version 7.2
<#
.SYNOPSIS
  Empaqueta el APK de laboratorio ya verificado, sin herramientas del SDK ni credenciales.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $ApkPath,
    [Parameter(Mandatory)] [ValidatePattern('^[a-fA-F0-9]{64}$')] [string] $ExpectedSha256,
    [Parameter(Mandatory)] [string] $Destination
)

$ErrorActionPreference = 'Stop'
$apk = Get-Item -LiteralPath $ApkPath
if ($apk.Name -notlike '*-debug.apk') { throw 'Solo se permiten los APK de depuración.' }
if ((Get-FileHash -LiteralPath $apk.FullName).Hash -ne $ExpectedSha256) { throw 'La suma del APK no coincide.' }
$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Destination)
if ([IO.Path]::GetExtension($output) -ne '.zip') { throw 'El destino debe ser un ZIP nuevo.' }

# Use an explicit allowlist. Do not collect workspace files or completed lab records.
$template = Join-Path $PSScriptRoot '..' 'lab' 'registro.csv'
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
    'apu-familia-debug.apk' = $apk.FullName
    'Test-ApuPhone.ps1' = Join-Path $PSScriptRoot 'Test-ApuPhone.ps1'
    'LEEME.md' = Join-Path $PSScriptRoot '..' 'lab' 'LEEME.md'
}
$zip = [IO.Compression.ZipFile]::Open($output, [IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($entry in $files.GetEnumerator()) {
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, $entry.Value, $entry.Key)
    }
    $csv = [IO.StreamWriter]::new($zip.CreateEntry('registro.csv').Open(), [Text.UTF8Encoding]::new($true))
    try { $csv.WriteLine(($blank | ConvertTo-Csv) -join "`r`n") } finally { $csv.Dispose() }
    $sums = [IO.StreamWriter]::new($zip.CreateEntry('SHA256SUMS.txt').Open())
    try { $sums.WriteLine("$($ExpectedSha256.ToLowerInvariant())  apu-familia-debug.apk") } finally { $sums.Dispose() }
} finally {
    $zip.Dispose()
}
$zip = [IO.Compression.ZipFile]::OpenRead($output)
try {
    $content = $zip.GetEntry('apu-familia-debug.apk').Open()
    try {
        if ((Get-FileHash -InputStream $content).Hash -ne $ExpectedSha256) { throw 'Error al verificar el APK empaquetado.' }
    } finally { $content.Dispose() }
} finally {
    $zip.Dispose()
}
Get-FileHash -LiteralPath $output
