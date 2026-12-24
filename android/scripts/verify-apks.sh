#!/usr/bin/env bash
# Inspect the actual merged manifests. Only the managed lab build may act as an admin.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ANDROID_HOME:?Configura ANDROID_HOME}"
tools="$ANDROID_HOME/build-tools/35.0.0"
export LC_ALL=C
debug=app/build/outputs/apk/debug/app-debug.apk
managed=app/build/outputs/apk/managed/app-managed.apk
personal=app/build/outputs/apk/personal/app-personal.apk
release=app/build/outputs/apk/release/app-release-unsigned.apk
"$tools/apksigner" verify --verbose "$debug"
"$tools/apksigner" verify --verbose "$managed"
"$tools/apksigner" verify --verbose "$personal"
for apk in "$debug" "$release" "$managed" "$personal"; do
  permissions=$("$tools/aapt" dump permissions "$apk")
  manifest=$("$tools/aapt" dump xmltree "$apk" AndroidManifest.xml)
  # Service bindings are attributes, not uses-permission elements.
  if grep -Eq 'android\.permission\.BIND_(ACCESSIBILITY_SERVICE|NOTIFICATION_LISTENER_SERVICE|VPN_SERVICE)' <<<"$manifest"; then
    echo "Servicio inesperado en $apk" >&2
    exit 1
  fi
  grep -Eq 'android:allowBackup\(.*\)=\(type 0x12\)0x0$' <<<"$manifest"
  grep -Eq 'android:usesCleartextTraffic\(.*\)=\(type 0x12\)0x0$' <<<"$manifest"
  package=app.apu.familia
  expected=(INTERNET ACCESS_NETWORK_STATE ACCESS_COARSE_LOCATION ACCESS_FINE_LOCATION
    FOREGROUND_SERVICE FOREGROUND_SERVICE_LOCATION POST_NOTIFICATIONS WAKE_LOCK RECEIVE_BOOT_COMPLETED)
  if [[ "$apk" == "$managed" ]]; then
    package+=.managed
    grep -Eq 'android:testOnly\(.*\)=\(type 0x12\)0xffffffff' <<<"$manifest"
    for token in BIND_DEVICE_ADMIN app.apu.familia.limits.LabAdmin app.apu.familia.limits.ReleaseReceiver android.app.device_admin; do
      grep -Fq "$token" <<<"$manifest"
    done
  elif grep -Eq 'BIND_DEVICE_ADMIN|LabAdmin|ReleaseReceiver|android\.app\.device_admin|DEVICE_ADMIN_ENABLED' <<<"$manifest"; then
    echo "Administrador inesperado en $apk" >&2
    exit 1
  elif [[ "$apk" == "$debug" ]]; then
    package+=.debug
  elif [[ "$apk" == "$personal" ]]; then
    package+=.personal
    expected+=(SYSTEM_ALERT_WINDOW)
  fi
  if [[ "$apk" != "$release" ]]; then
    expected+=(PACKAGE_USAGE_STATS FOREGROUND_SERVICE_SPECIAL_USE)
    grep -qF 'app.apu.familia.limits.LimitService' <<<"$manifest"
    grep -qF 'android.intent.category.LAUNCHER' <<<"$(sed -n '/E: queries/,/E: application/p' <<<"$manifest")"
  elif grep -qF 'LimitService' <<<"$manifest" ||
       grep -qF 'android.intent.category.LAUNCHER' <<<"$(sed -n '/E: queries/,/E: application/p' <<<"$manifest")"; then
    echo "Servicio o consultas de laboratorio en el APK de distribución." >&2
    exit 1
  elif grep -Eq 'android:debuggable\(.*\)=\(type 0x12\)0xffffffff' <<<"$manifest"; then
    echo "El APK de distribución permite depuración." >&2
    exit 1
  fi
  grep -Fxq "package: $package" <<<"$permissions"
  allowed=$(printf '%s\n' "${expected[@]/#/android.permission.}" "$package.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION" | sort)
  actual=$(awk -F"'" '/^uses-permission/ {print $2}' <<<"$permissions" | sort)
  if ! diff -u <(printf '%s\n' "$allowed") <(printf '%s\n' "$actual"); then
    echo "Permisos inesperados en $apk" >&2
    exit 1
  fi
  sha256sum "$apk"
done

fixture=fixture/build/outputs/apk/debug/fixture-debug.apk
"$tools/apksigner" verify "$fixture"
permissions=$("$tools/aapt" dump permissions "$fixture")
grep -Fxq 'package: app.apu.lab.reading' <<<"$permissions"
if grep -q '^uses-permission' <<<"$permissions"; then
  echo 'La aplicación de lectura debe carecer de permisos.' >&2
  exit 1
fi
grep -Eq 'android:testOnly\(.*\)=\(type 0x12\)0xffffffff' <<<"$("$tools/aapt" dump xmltree "$fixture" AndroidManifest.xml)"
sha256sum "$fixture"
