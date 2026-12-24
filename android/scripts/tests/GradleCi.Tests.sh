#!/usr/bin/env bash
set -euo pipefail
script="$(cd "$(dirname "$0")/.." && pwd)/ci-gradle.sh"
tmp=$(mktemp -d)
trap 'rm -f -- "$tmp/gradlew" "$tmp/calls"; rmdir -- "$tmp"' EXIT
cd "$tmp"
cat > gradlew <<'STUB'
set -eu
[[ "$*" == "--no-daemon --console=plain :app:testDebugUnitTest" ]] || exit 2
echo call >> calls
case "$scenario" in
  success) exit 0 ;;
  compiler) echo 'e: compilation error'; exit 1 ;;
  failing-test) echo 'There were failing tests. Connection timed out'; exit 1 ;;
  forbidden) echo 'Could not GET artifact. Received status code 403'; exit 1 ;;
  recovered) if [[ $(wc -l < calls) == 2 ]]; then exit 0; fi ;;
esac
echo 'Could not GET artifact. Received status code 503'
exit 1
STUB
sleep() { [[ $1 == 10 ]]; }
export -f sleep
export scenario
for scenario in success compiler failing-test forbidden recovered outage; do
  : > calls
  result=0
  bash "$script" :app:testDebugUnitTest >/dev/null || result=$?
  expected=1
  count=1
  if [[ $scenario == success || $scenario == recovered ]]; then expected=0; fi
  if [[ $scenario == outage || $scenario == recovered ]]; then count=2; fi
  if [[ $result != "$expected" || $(wc -l < calls) != "$count" ]]; then
    echo "Unexpected retry behavior: $scenario" >&2
    exit 1
  fi
done
echo "Verified 6 Gradle CI scenarios."
