#!/usr/bin/env bash
# Only for disposable emulators. Never touch USB devices or an arbitrary adb target.
set -euo pipefail
if [[ ${APU_TEST_EMULATOR:-} != 1 ]]; then
  echo "Define APU_TEST_EMULATOR=1 solo para un emulador desechable." >&2
  exit 2
fi
case "${1:-permissions}" in
  core|permissions|usage|location|limits|threshold) ;;
  *) echo "Uso: verify-emulator.sh [core|permissions|usage|location|limits|threshold]" >&2; exit 2 ;;
esac
serial=$(adb -e get-serialno | tr -d '\r')
[[ $serial =~ ^emulator-[0-9]+$ ]] || exit 2
phone() { adb -s "$serial" "$@"; }
prop() { phone shell getprop "$1" | tr -d '\r'; }
[[ $(prop ro.hardware) =~ ^(ranchu|goldfish)$ ]] || exit 2
[[ $(prop ro.boot.qemu) == 1 || $(prop ro.kernel.qemu) == 1 ]] || exit 2
[[ $(prop sys.boot_completed) == 1 ]] || exit 2
sdk=$(prop ro.build.version.sdk)
[[ $sdk =~ ^[0-9]+$ && $sdk -ge 26 ]] || exit 2
pkg=app.apu.familia.debug
phone shell pm path "$pkg" | grep -q '^package:'
phone shell pm path "$pkg.test" | grep -q '^package:'
instrument() {
  local expected="$1" result
  shift
  result=$(phone shell am instrument -w "$@" \
    "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r')
  printf '%s\n' "$result"
  grep -Fxq "OK ($expected)" <<<"$result"
  if grep -qE '(^|:[[:space:]]*)[.I]*I[.I]*$|^INSTRUMENTATION_(FAILED|ABORTED)' <<<"$result"; then return 1; fi
}
run_case() {
  echo "APU API $sdk · $2"
  instrument '1 test' -e "$1" "$2" -e class "app.apu.familia.$3"
}
if [[ ${1:-permissions} == core ]]; then
  echo "APU API $sdk · core"
  classes=app.apu.familia.data.PhoneInstallationTest
  classes+=,app.apu.familia.ui.PairingScreenTest
  classes+=,app.apu.familia.location.LocationStorageTest
  instrument '5 tests' -e class "$classes"
  exit 0
fi
permission() { phone shell pm "$1" "$pkg" "android.permission.$2"; }
usage() { phone shell cmd appops set "$pkg" GET_USAGE_STATS "$1"; }
location_case() { run_case apuPermissions "$1" location.PermissionMatrixTest; }
cleanup() {
  usage default || true
  permission revoke ACCESS_FINE_LOCATION || true
  permission revoke ACCESS_COARSE_LOCATION || true
  if (( sdk >= 33 )); then permission revoke POST_NOTIFICATIONS || true; fi
}
trap cleanup EXIT
if [[ ${1:-permissions} == threshold ]]; then
  (( sdk >= 28 )) || exit 2
  usage allow
  if (( sdk >= 33 )); then permission grant POST_NOTIFICATIONS; fi
  # Guarantee a fresh interactive event without changing the system clock.
  phone shell input keyevent KEYCODE_SLEEP
  sleep 2
  phone shell input keyevent KEYCODE_WAKEUP
  phone shell input keyevent 82
  run_case apuThreshold yes limits.LimitThresholdTest
  phone shell input keyevent KEYCODE_HOME
  exit 0
fi
if [[ ${1:-permissions} == limits ]]; then
  (( sdk >= 28 )) || exit 2
  usage allow
  if (( sdk >= 33 )); then permission grant POST_NOTIFICATIONS; fi
  echo "APU API $sdk · limits"
  instrument '1 test' -e apuLimits yes -e apuCapture "${APU_LIMIT_CAPTURE:-no}" -e class 'app.apu.familia.limits.LimitsTest#explicitLocalLimitsAndVisibleSession'
  usage deny
  instrument '1 test' -e apuRest yes -e class 'app.apu.familia.limits.LimitsTest#restIsIndependentFromUsageAccess'
  exit 0
fi
if [[ ${1:-permissions} == usage ]]; then
  (( sdk >= 28 )) || exit 2
  usage allow
  phone shell input keyevent KEYCODE_SLEEP
  sleep 2
  phone shell input keyevent KEYCODE_WAKEUP
  phone shell input keyevent 82
  run_case apuUsageFixture yes usage.UsageWorkflowTest
  exit 0
fi
if [[ ${1:-permissions} == location ]]; then
  if (( sdk >= 33 )); then permission grant POST_NOTIFICATIONS; fi
  permission grant ACCESS_COARSE_LOCATION
  permission grant ACCESS_FINE_LOCATION
  run_case apuFixture yes location.EmulatorRoundTripTest
  exit 0
fi
usage deny
if (( sdk >= 33 )); then permission grant POST_NOTIFICATIONS; fi
permission revoke ACCESS_FINE_LOCATION
permission revoke ACCESS_COARSE_LOCATION
location_case denied
permission grant ACCESS_COARSE_LOCATION
location_case coarse
if (( sdk >= 33 )); then
  permission revoke POST_NOTIFICATIONS
  location_case silent
  permission grant POST_NOTIFICATIONS
fi
permission grant ACCESS_FINE_LOCATION
location_case precise
if (( sdk >= 28 )); then
  run_case apuUsage deny usage.UsageAccessTest
  usage allow
  phone shell input keyevent KEYCODE_SLEEP
  sleep 2
  phone shell input keyevent KEYCODE_WAKEUP
  phone shell input keyevent 82
  run_case apuUsage allow usage.UsageAccessTest
else
  run_case apuUsage unsupported usage.UsageAccessTest
fi
