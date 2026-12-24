#!/usr/bin/env bash
# Run from android/. Keep compiler and test failures fatal on the first try.
set -euo pipefail
log=$(mktemp)
trap 'rm -f -- "$log"' EXIT
for attempt in 1 2; do
  if bash gradlew --no-daemon --console=plain "$@" 2>&1 | tee "$log"; then
    exit 0
  fi
  if grep -Eiq '(^e: |compilation error|there were failing tests|lint found errors|checksum verification failed|verification of gradle distribution failed)' "$log"; then
    break
  fi
  if ! grep -Eiq 'Downloading https://|Could not (GET|HEAD|download)|Could not resolve (all |plugin )|Could not install Gradle distribution' "$log" ||
     ! grep -Eiq '(UnknownHostException|SocketTimeoutException|ConnectException|Connection reset|[Tt]imed out|Temporary failure in name resolution|status code (429|50[0234])|HTTP response code: (429|50[0234]))' "$log"; then
    break
  fi
  if (( attempt == 1 )); then
    echo '::warning::Fallo temporal de red durante una descarga de Gradle. Se reintentará una vez.'
    sleep 10
  else
    echo '::error::La descarga de Gradle o de una dependencia volvió a fallar por un error de red.'
  fi
done
exit 1
