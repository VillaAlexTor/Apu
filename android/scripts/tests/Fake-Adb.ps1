# Accept only read operations used by the preflight. All output is synthetic.
$command = $args -join ' '
if (-not $command.StartsWith('-P 15062 ')) { throw 'Unexpected ADB port' }
$command = $command.Substring(9)
$state = $env:APU_MOCK_CONNECTION
if ($command -eq 'devices -l') {
    'List of devices attached'
    switch ($state) {
        'empty' { }
        'emulated' { 'emulator-5554 device transport_id:1' }
        'denied' { 'private-id unauthorized transport_id:1' }
        'offline' { 'private-id offline transport_id:1' }
        'multiple' { 'private-id device transport_id:1'; 'private-id-2 device transport_id:2' }
        default { 'private-id device product:test model:demo transport_id:1' }
    }
    exit 0
}
if ($command -eq '-d get-serialno') {
    if ($state -eq 'wireless') { exit 1 }
    if ($state -eq 'swapped') { 'private-id-2' } else { 'private-id' }
    exit 0
}
if ($state -eq 'no-inspect') { throw 'Unexpected device read' }
if (-not $command.StartsWith('-t 1 shell ')) { throw 'Transport not pinned' }
$command = $command.Substring(11)
if ($state.StartsWith('personal-')) {
    if ($command -match 'app\.apu\.familia\.debug') { throw 'Wrong test package' }
    if ($state.StartsWith('personal-display-')) {
        $values = switch ($state) {
            'personal-display-dark' { '0', '2', '1.30' }
            'personal-display-light' { '2', '1', '1' }
            'personal-display-auto' { '1', '0', '0.85' }
            'personal-display-custom' { '2', '3', '2.0' }
            'personal-display-changed' { '0', '2', '1.30' }
            'personal-display-unavailable' { 'null', '5', '9.0' }
            default { '0 private-id', '2 private-id', '1.30 private-id' }
        }
        switch ($command) {
            'settings --user 10 get secure navigation_mode' { $values[0]; exit 0 }
            'settings --user 10 get secure ui_night_mode' { $values[1]; exit 0 }
            'settings --user 10 get system font_scale' {
                if ($state -eq 'personal-display-changed') { $env:APU_MOCK_CONNECTION = 'personal-after-change' }
                $values[2]
                exit 0
            }
        }
    }
    if ($state -eq 'personal-after-change' -and $command -eq 'am get-current-user') { '0'; exit 0 }
    if ($command -eq 'pm path --user 10 app.apu.lab.reading' -and $state.StartsWith('personal-kit-')) {
        if ($state -eq 'personal-kit-missing') { exit 1 }
        if ($state -eq 'personal-kit-wrong') { 'package:/data/app/other-app-1/base.apk' }
        else { 'package:/data/app/app.apu.lab.reading-1/base.apk' }
        exit 0
    }
    if ($command -eq 'sha256sum /data/app/app.apu.lab.reading-1/base.apk' -and $state.StartsWith('personal-kit-')) {
        if ($state -eq 'personal-kit-unreadable') { exit 1 }
        $hash = if ($state -eq 'personal-kit-different') { '0' * 64 } else { (Get-FileHash -LiteralPath $PSCommandPath).Hash }
        "$hash  /data/app/private-id"
        exit 0
    }
    if ($command -eq 'cmd appops get --user 10 app.apu.familia.personal SYSTEM_ALERT_WINDOW') {
        if ($state -eq 'personal-denied') { 'SYSTEM_ALERT_WINDOW: ignore' }
        elseif ($state -eq 'personal-missing') { 'No operations.' }
        else { 'SYSTEM_ALERT_WINDOW: allow; time=private-id' }
        exit 0
    }
    if ($command -eq 'pm path --user 10 app.apu.familia.personal') {
        if ($state -eq 'personal-wrong') { 'package:/data/app/~~a-b==/app.apu.familia.debug-0+/base.apk' }
        else { 'package:/data/app/~~a-b==/app.apu.familia.personal-0+/base.apk' }
        exit 0
    }
    $command = $command.Replace('app.apu.familia.personal','app.apu.familia.debug')
}
switch ($command) {
    'getprop ro.kernel.qemu' { if ($state -eq 'qemu') { '1' } }
    'getprop ro.boot.qemu' { '0' }
    'getprop ro.build.version.sdk' { if ($state -eq 'old') { '26' } else { '35' } }
    'pm path --user 10 app.apu.familia.debug' {
        if ($state -eq 'missing') { exit 1 }
        if ($state -eq 'other-app') { 'package:/data/app/private-id/other-app/base.apk'; exit 0 }
        if ($state -eq 'invalid-path') { 'package:/data/app/../app.apu.familia.debug-1/base.apk'; exit 0 }
        'package:/data/app/~~a-b==/app.apu.familia.debug-0+/base.apk'
    }
    'sha256sum /data/app/~~a-b==/app.apu.familia.debug-0+/base.apk' {
        if ($state -eq 'unreadable') { exit 1 }
        $digest = if ($state -eq 'different') { '0' * 64 } else { (Get-FileHash -LiteralPath $PSCommandPath).Hash }
        "$digest  /data/app/private-id"
    }
    'dumpsys package app.apu.familia.debug' {
        '    versionName=0.3.0'
        '    User 0: installed=true'
        '      android.permission.ACCESS_FINE_LOCATION: granted=true'
        if ($state -eq 'other-profile') { '    User 10: installed=false' } else { '    User 10: installed=true' }
        '      android.permission.ACCESS_COARSE_LOCATION: granted=true, flags=[]'
        '      android.permission.ACCESS_FINE_LOCATION: granted=false'
        '      android.permission.POST_NOTIFICATIONS: granted=true'
    }
    'am get-current-user' { if ($state -eq 'unknown-profile') { exit 1 }; '10' }
    'cmd appops get --user 10 app.apu.familia.debug GET_USAGE_STATS' {
        if ($state -eq 'usage-off') { 'GET_USAGE_STATS: ignore' } else { 'GET_USAGE_STATS: allow; time=private-id' }
    }
    default { throw 'Unexpected ADB command' }
}
exit 0
