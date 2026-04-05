#!/usr/bin/env bash

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"

SDK_ROOT=""
for candidate in \
  "${REPO_ROOT}"/VolcengineRTC_QuickStart_Linux_Terminal_*/QuickStart_Terminal_Demo/third_party/Linux/VolcEngineRTC_x86 \
  "${REPO_ROOT}"/VolcengineRTC_QuickStart_Linux_Terminal_*/QuickStart_Terminal_Demo/third_party/Linux/VolcEngineRTC_arm \
  "${REPO_ROOT}"/VolcEngineRTC_Linux_*; do
  if [[ -f "${candidate}/include/bytertc_engine.h" ]]; then
    SDK_ROOT="${candidate}"
    break
  fi
done

if [[ -z "${SDK_ROOT}" ]]; then
  echo "VolcEngineRTC Linux SDK not found under ${REPO_ROOT}"
  exit 1
fi

if ! command -v g++ >/dev/null 2>&1; then
  echo "g++ not found, please install build-essential first"
  exit 1
fi

OUTPUT="${SCRIPT_DIR}/rtc_helper"

g++ \
  -std=c++17 \
  -O2 \
  -fPIC \
  -pthread \
  "${SCRIPT_DIR}/rtc_helper.cpp" \
  -I"${SDK_ROOT}/include" \
  -L"${SDK_ROOT}/lib" \
  -Wl,-rpath,'$ORIGIN' \
  -lVolcEngineRTC \
  -lGL \
  -lpulse-simple \
  -lpulse \
  -latomic \
  -o "${OUTPUT}"

echo "Built ${OUTPUT}"
