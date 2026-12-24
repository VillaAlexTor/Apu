#!/usr/bin/env bash
# Synthetic tests only. Refuse USB, existing profiles, and unmatched APKs.
set -euo pipefail
if [[ ${APU_TEST_PERSONAL_EMULATOR:-} != 1 ]]; then
  echo 'Requiere APU_TEST_PERSONAL_EMULATOR=1 en un emulador desechable de APU.' >&2
  exit 2
fi
mode=${1:-all}
case "$mode" in all|permissions|choice|timer|minute|revoke|unlink|offline|interruptions) ;; *) exit 2 ;; esac
serial=$(adb -e get-serialno | tr -d '\r')
[[ $serial =~ ^emulator-[0-9]+$ ]] || exit 2
phone() { adb -s "$serial" "$@"; }
prop() { phone shell getprop "$1" | tr -d '\r'; }
[[ $(prop ro.hardware) =~ ^(ranchu|goldfish)$ ]] || exit 2
[[ $(prop ro.boot.qemu) == 1 || $(prop ro.kernel.qemu) == 1 ]] || exit 2
[[ $(prop sys.boot_completed) == 1 ]] || exit 2
sdk=$(prop ro.build.version.sdk)
[[ $sdk =~ ^[0-9]+$ && $sdk -ge 28 ]] || exit 2
avd=$(phone emu avd name | tr -d '\r' | sed -n '1p')
[[ $avd == "apu$sdk" ]] || exit 2
[[ $(phone shell am get-current-user | tr -d '\r') == 0 ]] || exit 2
pkg=app.apu.familia.personal
target=app.apu.lab.reading
cd "$(dirname "${BASH_SOURCE[0]}")/.."
check_apk() {
  local name="$1" apk="$2" installed path expected actual manifest flag
  installed=$(phone shell pm path "$name" | tr -d '\r')
  [[ $installed =~ ^package:/data/app/[a-zA-Z0-9_~.+/=-]+/base\.apk$ ]] || exit 2
  path=$(cut -d: -f2 <<<"$installed")
  expected=$(sha256sum "$apk" | cut -d' ' -f1)
  actual=$(phone shell sha256sum "$path" | cut -d' ' -f1)
  [[ $expected =~ ^[0-9a-f]{64}$ && $expected == "$actual" ]] || exit 2
  if [[ $name != "$pkg.test" ]]; then
    manifest=$("$ANDROID_HOME/build-tools/35.0.0/aapt" dump xmltree "$apk" AndroidManifest.xml)
    for flag in debuggable; do
      grep -Eq "android:$flag\\(.*\\)=\\(type 0x12\\)0xffffffff" <<<"$manifest" || exit 2
    done
    if [[ $name == "$target" ]]; then
      grep -Eq 'android:testOnly\(.*\)=\(type 0x12\)0xffffffff' <<<"$manifest" || exit 2
    else
      grep -Fq 'android.permission.SYSTEM_ALERT_WINDOW' <<<"$manifest" || exit 2
      if grep -Eq 'BIND_DEVICE_ADMIN|BIND_ACCESSIBILITY_SERVICE' <<<"$manifest"; then exit 2; fi
    fi
  fi
}
check_apk "$pkg" app/build/outputs/apk/personal/app-personal.apk
check_apk "$pkg.test" app/build/outputs/apk/androidTest/personal/app-personal-androidTest.apk
check_apk "$target" fixture/build/outputs/apk/debug/fixture-debug.apk
instrument() {
  local result
  echo "APU API $sdk · $1"
  # On Pie, the previous pause can leave Reading in front of the next test
  # activity. Wait for Home before starting a fresh Compose hierarchy.
  if (( sdk == 28 )); then
    phone shell am start -W -a android.intent.action.MAIN -c android.intent.category.HOME >/dev/null
  fi
  result=$(timeout 360 adb -s "$serial" shell am instrument -w -e apuPersonal yes -e apuCapture "${APU_LIMIT_CAPTURE:-no}" \
    -e class "app.apu.familia.limits.$1" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r')
  printf '%s\n' "$result"
  grep -Fxq 'OK (1 test)' <<<"$result"
  if grep -qE '(^|:[[:space:]]*)[.I]*I[.I]*$|^INSTRUMENTATION_(FAILED|ABORTED)' <<<"$result"; then return 1; fi
}
usage() { phone shell cmd appops set "$pkg" GET_USAGE_STATS "$1"; }
screen() { phone shell cmd appops set "$pkg" SYSTEM_ALERT_WINDOW "$1"; }
cleanup() {
  local failed=0
  screen default || failed=1
  usage default || failed=1
  if (( sdk >= 33 )); then phone shell pm revoke "$pkg" android.permission.POST_NOTIFICATIONS || failed=1; fi
  if (( failed )); then echo 'Revisa los permisos del emulador.' >&2; exit 1; fi
}
trap cleanup EXIT
if (( sdk >= 33 )); then phone shell pm grant "$pkg" android.permission.POST_NOTIFICATIONS; fi
if [[ $mode == all || $mode == permissions ]]; then
  usage deny
  screen deny
  instrument 'PersonalPauseTest#deniedPermissionOnlyAllowsNotices'
  usage allow
  instrument 'PersonalPauseTest#deniedPermissionOnlyAllowsNotices'
fi
usage allow
screen allow
if [[ $mode == all || $mode == interruptions ]]; then
  if (( sdk >= 33 )); then
    phone shell pm revoke "$pkg" android.permission.POST_NOTIFICATIONS
    instrument 'PersonalPauseTest#deniedNotificationsPreventStartingEvenWithBothAccesses'
    phone shell pm grant "$pkg" android.permission.POST_NOTIFICATIONS
  fi
  instrument 'PersonalPauseTest#sleepAndSystemSettingsAreNeverCovered'
fi
if [[ $mode == all || $mode == choice ]]; then
  instrument 'PersonalPauseTest#explicitChoiceCoversOnlySelectedAppAndIsReversible'
fi
if [[ $mode == all || $mode == offline ]]; then
  instrument 'PersonalPauseTest#offlineRulesAreIsolatedFromLinkAndCanStartAPause'
fi
if [[ $mode == all || $mode == timer ]]; then
  instrument 'PersonalPauseTest#endingRestRemovesScreenWhileKeepingSession'
fi
if [[ $mode == all || $mode == minute ]]; then
  phone shell input keyevent KEYCODE_SLEEP
  sleep 2
  phone shell input keyevent KEYCODE_WAKEUP
  phone shell input keyevent 82
  instrument 'PersonalPauseTest#realMinuteTriggersPauseAndNotificationReleases'
fi
if [[ $mode == all || $mode == unlink ]]; then
  instrument 'PersonalPauseTest#unlinkClearsPauseAndRules'
fi
if [[ $mode == all || $mode == revoke ]]; then
  instrument 'PersonalPauseTest#losingUsagePermissionEndsVisiblePause'
fi
phone shell input keyevent KEYCODE_HOME
