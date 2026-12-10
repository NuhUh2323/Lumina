#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p work dist
bash scripts/kernel.sh
bash scripts/live.sh
