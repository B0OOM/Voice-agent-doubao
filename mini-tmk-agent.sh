#!/usr/bin/env bash

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export MINI_TMK_AGENT_CALLER_CWD="${PWD}"

cd "${SCRIPT_DIR}/backend"
exec go run ./cmd/mini-tmk-agent "$@"
