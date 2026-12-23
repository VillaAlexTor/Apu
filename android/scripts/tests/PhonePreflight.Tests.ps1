#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
$probe = Join-Path $PSScriptRoot '..' 'Test-ApuPhone.ps1'
$fake = Join-Path $PSScriptRoot 'Fake-Adb.ps1'
$before = $env:APU_MOCK_CONNECTION
try {
    $cases = @{
        empty='NoDevice'; emulated='Emulator'; denied='Unauthorized'; offline='NotReady'
        multiple='MultipleDevices'; wireless='UsbNotConfirmed'; qemu='Emulator'
        'no-inspect'='UsbConnected'; missing='UsbConnected'; old='UsbConnected'
        different='UsbConnected'; ready='UsbConnected'
        swapped='UsbNotConfirmed'; 'unknown-profile'='UsbConnected'; 'other-profile'='UsbConnected'
        'other-app'='UsbConnected'; 'invalid-path'='UsbConnected'; unreadable='UsbConnected'; 'usage-off'='UsbConnected'
    }
    foreach ($entry in $cases.GetEnumerator()) {
        $env:APU_MOCK_CONNECTION = $entry.Key
        $result = & $probe -AdbPath $fake -Port 15062 -Inspect:($entry.Key -ne 'no-inspect') -ApkPath $fake
        if ($result.Connection -ne $entry.Value) { throw "Incorrect status for $($entry.Key)" }
        if (($result | ConvertTo-Json) -match 'private-id|transport_id|data/app|product:') { throw 'Private information leaked' }
        switch ($entry.Key) {
            'ready' {
                if ($result.DebugVersion -ne '0.3.0' -or $result.AndroidApi -ne 35 -or
                    $result.Approximate -ne 'Granted' -or $result.Precise -ne 'Denied' -or
                    $result.Notifications -ne 'Granted' -or $result.UsageAccess -ne 'Allowed' -or
                    $result.InstalledApk -ne 'Match') { throw 'Unexpected permission or package result' }
            }
            'missing' { if ($result.Package -ne 'MissingOrUnsupported') { throw 'Expected missing package' } }
            'old' { if ($result.UsageAccess -ne 'Unsupported') { throw 'Expected unsupported OS' } }
            'different' { if ($result.InstalledApk -ne 'Different') { throw 'Expected APK mismatch' } }
            'unreadable' { if ($result.InstalledApk -ne 'Unreadable') { throw 'Unreadable APK' } }
            'unknown-profile' { if ($result.Package -ne 'ProfileUnknown') { throw 'Cannot assume the owner profile' } }
            'other-profile' {
                if ($result.Package -ne 'ProfileChanged' -or $result.InstalledApk -ne 'NotChecked' -or
                    $result.Precise -ne 'Unknown' -or $result.Approximate -ne 'Unknown' -or
                    $result.UsageAccess -ne 'Unknown' -or $result.Notifications -ne 'Unknown') { throw 'Inactive profile used' }
            }
            { $_ -in 'invalid-path','other-app' } {
                if ($result.Package -ne 'MissingOrUnsupported' -or $result.InstalledApk -ne 'NotChecked') {
                    throw 'Unexpected package path accepted'
                }
            }
            'usage-off' { if ($result.UsageAccess -ne 'NotAllowed') { throw 'Ignored usage access' } }
        }
    }
    "Verified $($cases.Count) isolated ADB scenarios."
} finally {
    $env:APU_MOCK_CONNECTION = $before
}
