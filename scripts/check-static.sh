#!/usr/bin/env bash
# Check that every built release binary is static and portable.
# Usage: scripts/check-static.sh [dist-dir]
# Env: EXPECTED_BINARIES (default 15) is the number of binaries to find.
set -euo pipefail

dist="${1:-dist}"
expected="${EXPECTED_BINARIES:-15}"
failed=0
count=0

# Binaries sit in goreleaser build dirs (dist/bigbang_<os>_<arch>...), not in archives.
while IFS= read -r -d '' bin; do
  count=$((count + 1))
  problems=()

  if ! go version -m "$bin" | grep -q 'CGO_ENABLED=0'; then
    problems+=("CGO_ENABLED=0 missing in build info")
  fi

  # Only linux binaries are ELF files.
  if [[ "$(head -c 4 "$bin" | od -An -c | tr -d ' ')" == '177ELF' ]]; then
    if ! file -b "$bin" | grep -q 'statically linked'; then
      problems+=("file does not report statically linked")
    fi
    if readelf -lW "$bin" | grep -q 'INTERP'; then
      problems+=("has INTERP program header")
    fi
  fi

  if [[ ${#problems[@]} -eq 0 ]]; then
    echo "OK   $bin"
  else
    echo "FAIL $bin: ${problems[*]}"
    failed=1
  fi
done < <(find "$dist" -type f \( -name bigbang -o -name bigbang.exe \) -path "$dist/bigbang_*" -print0 | sort -z)

echo "Binaries checked: $count (expected $expected)"
if [[ $count -eq 0 ]]; then
  echo "FAIL no binaries found in $dist"
  failed=1
elif [[ $count -ne $expected ]]; then
  echo "FAIL expected $expected binaries, found $count"
  failed=1
fi

# Smoke test: run the linux amd64 binary in distroless/static (no libc, no shell).
amd64_bin="$(find "$dist" -type f -name bigbang -path "$dist/bigbang_linux_amd64*" | head -n 1)"
runtime=""
for candidate in docker podman; do
  if command -v "$candidate" >/dev/null 2>&1 && "$candidate" info >/dev/null 2>&1; then
    runtime="$candidate"
    break
  fi
done

if [[ -z "$runtime" ]]; then
  echo "SKIP smoke test: no working docker or podman"
elif [[ -z "$amd64_bin" ]]; then
  echo "FAIL smoke test: linux amd64 binary not found"
  failed=1
else
  abs_bin="$(cd "$(dirname "$amd64_bin")" && pwd)/$(basename "$amd64_bin")"
  if "$runtime" run --rm --platform linux/amd64 -v "$abs_bin:/bigbang:ro,z" gcr.io/distroless/static-debian12 /bigbang version; then
    echo "OK   smoke test ($runtime, distroless/static)"
  else
    echo "FAIL smoke test ($runtime, distroless/static)"
    failed=1
  fi
fi

exit "$failed"
