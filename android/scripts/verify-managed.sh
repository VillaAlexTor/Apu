#!/usr/bin/env bash
# Never provision a USB phone or an existing user profile. Requires a disposable,
# freshly created APU emulator and the two test-only packages.
set -euo pipefail
if [[ ${APU_TEST_MANAGED_EMULATOR:-} != 1 ]]; then
  echo 'Solo para un emulador desechable de APU. Requiere APU_TEST_MANAGED_EMULATOR=1.' >&2
  exit 2
fi
case "${1:-all}" in all|choice|timer|minute|policy|permission) ;; *) exit 2 ;; esac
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
pkg=app.apu.familia.managed
target=app.apu.lab.reading
owner="$pkg/app.apu.familia.limits.LabAdmin"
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
    for flag in testOnly debuggable; do
      grep -Eq "android:$flag\\(.*\\)=\\(type 0x12\\)0xffffffff" <<<"$manifest" || exit 2
    done
  fi
}
check_apk "$pkg" app/build/outputs/apk/managed/app-managed.apk
check_apk "$pkg.test" app/build/outputs/apk/androidTest/managed/app-managed-androidTest.apk
check_apk "$target" fixture/build/outputs/apk/debug/fixture-debug.apk
instrument() {
  local result
  echo "APU API $sdk · $1"
  result=$(phone shell am instrument -w -e apuManaged yes -e apuCapture "${APU_LIMIT_CAPTURE:-no}" \
    -e class "app.apu.familia.limits.$1" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r')
  printf '%s\n' "$result"
  grep -Fxq 'OK (1 test)' <<<"$result"
  if grep -qE '(^|:[[:space:]]*)[.I]*I[.I]*$|^INSTRUMENTATION_(FAILED|ABORTED)' <<<"$result"; then return 1; fi
}
usage() { phone shell cmd appops set "$pkg" GET_USAGE_STATS "$1"; }
provisioned=0
cleanup() {
  local failed=0
  if (( provisioned )); then
    phone shell dpm remove-active-admin "$owner" || failed=1
  fi
  usage default || failed=1
  if (( sdk >= 33 )); then phone shell pm revoke "$pkg" android.permission.POST_NOTIFICATIONS || failed=1; fi
  if (( failed )); then echo 'No se confirmó la limpieza del emulador.' >&2; exit 1; fi
}
trap cleanup EXIT
if (( sdk >= 33 )); then phone shell pm grant "$pkg" android.permission.POST_NOTIFICATIONS; fi
instrument 'ManagedLimitsTest#unavailableBeforeEnrollment'
result=$(phone shell dpm set-device-owner "$owner")
printf '%s\n' "$result"
grep -q 'Success' <<<"$result"
provisioned=1
if [[ ${1:-all} == all || ${1:-} == policy ]]; then
  instrument 'ManagedLimitsTest#respectsPriorSuspensionsAndRecoversOwnJournal'
  instrument 'ManagedLimitsTest#clearingTheLinkReleasesImmediatelyAndRemovesRules'
fi
if [[ ${1:-all} == all || ${1:-} == choice ]]; then
  usage deny
  instrument 'ManagedChoiceTest#generalRestNeedsAnExplicitSelectionAndCanBeStopped'
fi
if [[ ${1:-all} == all || ${1:-} == permission ]]; then
  usage allow
  instrument 'ManagedChoiceTest#losingUsageAccessDuringSelectionExplainsHowToRecover'
fi
if [[ ${1:-all} == all || ${1:-} == timer ]]; then
  usage deny
  instrument 'ManagedLimitsTest#releasesWhenClockLeavesRest'
fi
if [[ ${1:-all} == all || ${1:-} == minute ]]; then
  usage allow
  phone shell input keyevent KEYCODE_SLEEP
  sleep 2
  phone shell input keyevent KEYCODE_WAKEUP
  phone shell input keyevent 82
  instrument 'ManagedLimitsTest#foregroundMinuteSuspendsAndNotificationReleases'
  phone shell input keyevent KEYCODE_HOME
fi
