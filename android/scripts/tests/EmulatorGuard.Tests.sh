#!/usr/bin/env bash
# Exercise the emulator guard with a shell function. Never invoke the host adb.
set -euo pipefail
cd "$(dirname "$0")/.."
adb() {
  if [[ $scenario == disabled ]]; then echo FORBIDDEN; return 1; fi
  case "$*" in
    '-e get-serialno')
      case "$scenario" in
        multiple) return 1 ;;
        usb) echo usb-fixture ;;
        *) echo emulator-5554 ;;
      esac ;;
    '-s emulator-5554 shell getprop ro.hardware')
      if [[ $scenario == hardware ]]; then echo phone; else echo ranchu; fi ;;
    '-s emulator-5554 shell getprop ro.boot.qemu')
      if [[ $scenario == native ]]; then echo 0; else echo 1; fi ;;
    '-s emulator-5554 shell getprop ro.kernel.qemu') echo 0 ;;
    '-s emulator-5554 shell getprop sys.boot_completed')
      if [[ $scenario == booting ]]; then echo 0; else echo 1; fi ;;
    '-s emulator-5554 shell getprop ro.build.version.sdk') echo 28 ;;
    '-s emulator-5554 emu avd name')
      if [[ $scenario == unrelated ]]; then echo Pixel; else echo apu28; fi ;;
    '-s emulator-5554 shell am get-current-user')
      if [[ $scenario == otheruser ]]; then echo 10; else echo 0; fi ;;
    '-s emulator-5554 shell pm path app.apu.familia.managed'*|'-s emulator-5554 shell pm path app.apu.familia.personal'*|'-s emulator-5554 shell pm path app.apu.lab.reading')
      echo package:/fixture/base.apk ;;
    '-s emulator-5554 shell pm path app.apu.familia.debug'*) echo package:/fixture/base.apk ;;
    '-s emulator-5554 shell am instrument -w '*)
      echo "test:$markers"
      echo "OK ($count tests)" ;;
    *) echo FORBIDDEN; return 1 ;;
  esac
}

for scenario in disabled multiple usb hardware native booting skipped incomplete passed; do
  export APU_TEST_EMULATOR=1
  markers=.....
  count=5
  case "$scenario" in
    disabled) unset APU_TEST_EMULATOR ;;
    skipped) markers=..I.. ;;
    incomplete) count=4 ;;
  esac
  # The tested script relies on errexit. Capture its status outside the subshell.
  set +e
  result=$(source ./verify-emulator.sh core 2>&1)
  status=$?
  set -e
  if [[ "$result" == *FORBIDDEN* ]]; then echo "Unexpected command in $scenario" >&2; exit 1; fi
  if [[ $scenario == passed ]]; then
    [[ $status == 0 && "$result" == *'OK (5 tests)'* ]]
  else
    [[ $status != 0 ]] || { echo "Guard failed for $scenario" >&2; exit 1; }
  fi
done
echo "Verified 9 emulator guard scenarios."

for scenario in disabled multiple usb hardware native booting unrelated otheruser ordinary; do
  export APU_TEST_MANAGED_EMULATOR=1
  if [[ $scenario == disabled ]]; then unset APU_TEST_MANAGED_EMULATOR; fi
  set +e
  result=$(source ./verify-managed.sh all 2>&1)
  status=$?
  set -e
  if [[ $status == 0 || "$result" == *FORBIDDEN* ]]; then
    echo "Managed guard failed for $scenario" >&2
    exit 1
  fi
done
echo "Verified 9 managed emulator guard scenarios."

for scenario in disabled multiple usb hardware native booting unrelated otheruser ordinary; do
  export APU_TEST_PERSONAL_EMULATOR=1
  if [[ $scenario == disabled ]]; then unset APU_TEST_PERSONAL_EMULATOR; fi
  set +e
  result=$(source ./verify-personal.sh all 2>&1)
  status=$?
  set -e
  if [[ $status == 0 || "$result" == *FORBIDDEN* ]]; then
    echo "Personal guard failed for $scenario" >&2
    exit 1
  fi
done
echo "Verified 9 personal emulator guard scenarios."
