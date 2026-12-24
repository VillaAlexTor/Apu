#Requires -Version 7.2
[CmdletBinding()]
param(
    [string] $ApkPath = (Join-Path $PSScriptRoot '..' '..' 'app' 'build' 'outputs' 'apk' 'debug' 'app-debug.apk'),
    [string] $PersonalApk,
    [string] $ReadingApk
)

$ErrorActionPreference = 'Stop'
$builder = Join-Path $PSScriptRoot '..' 'New-ApuPhoneKit.ps1'
$target = Join-Path ([IO.Path]::GetTempPath()) ("apu-lab-" + [guid]::NewGuid().ToString('N') + '.zip')
$expected = (Get-FileHash -LiteralPath $ApkPath).Hash
try {
    $rejected = $false
    try { & $builder -ApkPath $ApkPath -ExpectedSha256 ('0' * 64) -Destination $target }
    catch { $rejected = $_.Exception.Message -like '*suma del APK*' }
    if (-not $rejected -or (Test-Path -LiteralPath $target)) { throw 'Unexpected APK accepted' }
    $digest = & $builder -ApkPath $ApkPath -ExpectedSha256 $expected -Destination $target
    if ((Get-FileHash -LiteralPath $target).Hash -ne $digest.Hash) { throw 'Incorrect ZIP digest' }
    $zip = [IO.Compression.ZipFile]::OpenRead($target)
    try {
        $names = 'apu-familia-debug.apk','LEEME.md','Test-ApuPhone.ps1','registro.csv','SHA256SUMS.txt'
        if (Compare-Object $names $zip.Entries.FullName -CaseSensitive) { throw 'Unexpected contents' }
        $reader = [IO.StreamReader]::new($zip.GetEntry('registro.csv').Open())
        try { $rows = @($reader.ReadToEnd() | ConvertFrom-Csv) } finally { $reader.Dispose() }
        if ($rows.Count -ne 23 -or ($rows.Caso | Sort-Object -Unique).Count -ne 23) { throw 'Missing or duplicate test cases' }
        foreach ($row in $rows) {
            if ($row.Resultado -ne 'Pendiente' -or -not $row.Caso) { throw 'Invalid case' }
            foreach ($field in $row.PSObject.Properties) {
                if ($field.Name -notin 'Caso','Resultado' -and $field.Value) { throw 'Nonempty phone record' }
            }
        }
    } finally { $zip.Dispose() }
    'Verified the lab APK, allowlisted ZIP contents and empty test records.'
} finally {
    if (Test-Path -LiteralPath $target) { Remove-Item -LiteralPath $target -Force }
}

if (!$PersonalApk -and !$ReadingApk) { return }
$options = @{
    Variant='personal'
    ApkPath=$PersonalApk
    ExpectedSha256=(Get-FileHash -LiteralPath $PersonalApk).Hash
    ReadingApk=$ReadingApk
    Destination=$target
}
try {
    $rejected = $false
    try { & $builder @options -ReadingSha256 ('0' * 64) }
    catch { $rejected = $_.Exception.Message -like '*lectura incorrecta*' }
    if (!$rejected -or (Test-Path -LiteralPath $target)) { throw 'Unexpected fixture accepted' }
    $digest = & $builder @options -ReadingSha256 (Get-FileHash -LiteralPath $ReadingApk).Hash
    if ((Get-FileHash -LiteralPath $target).Hash -ne $digest.Hash) { throw 'Incorrect ZIP digest' }
    $zip = [IO.Compression.ZipFile]::OpenRead($target)
    try {
        $names = 'apu-familia-personal.apk','lectura-prueba.apk','LEEME.md','Test-ApuPhone.ps1','registro.csv','SHA256SUMS.txt'
        if (Compare-Object $names $zip.Entries.FullName -CaseSensitive) { throw 'Unexpected personal kit contents' }
        $reader = [IO.StreamReader]::new($zip.GetEntry('registro.csv').Open())
        try { $rows = @($reader.ReadToEnd() | ConvertFrom-Csv) } finally { $reader.Dispose() }
        if ($rows.Count -ne 21 -or ($rows.Caso | Sort-Object -Unique).Count -ne 21) { throw 'Missing personal records' }
        foreach ($row in $rows) {
            if ($row.Resultado -ne 'Pendiente' -or !$row.Caso) { throw 'Invalid personal test case' }
            foreach ($field in $row.PSObject.Properties) {
                if ($field.Name -notin 'Caso','Resultado' -and $field.Value) { throw 'Nonempty phone record' }
            }
        }
    } finally { $zip.Dispose() }
    'Verified the Personal APK, reading fixture, kit contents and 21 pending records.'
} finally {
    if (Test-Path -LiteralPath $target) { Remove-Item -LiteralPath $target -Force }
}
