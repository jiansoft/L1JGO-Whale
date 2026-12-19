#!/usr/bin/env bash
# 逐套件檢查測試涵蓋率，任何套件低於門檻就以非 0 結束。
#   用法：tools/check_coverage.sh [門檻百分比，預設 95]
# 需要 L1JGO_TEST_DSN（PostgreSQL），否則資料庫測試會被略過，涵蓋率會偏低。
# cmd/* 是啟動程式，不計入；沒有測試檔的套件也不計。
set -euo pipefail

threshold="${1:-95}"
profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT

if [ -z "${L1JGO_TEST_DSN:-}" ]; then
  echo "警告：未設定 L1JGO_TEST_DSN，資料庫測試會被略過，涵蓋率可能不足" >&2
fi

go test ./internal/... -count=1 -coverprofile="$profile"

awk -v min="$threshold" '
NR == 1 { next }
{
  split($1, loc, ":")
  file = loc[1]
  sub(/\/[^\/]+$/, "", file)
  total[file] += $2
  if ($3 > 0) covered[file] += $2
}
END {
  bad = 0
  for (pkg in total) {
    pct = covered[pkg] * 100 / total[pkg]
    mark = "ok  "
    if (pct < min) { mark = "FAIL"; bad = 1 }
    printf "%s %-60s %6.2f%%  (%d/%d)\n", mark, pkg, pct, covered[pkg], total[pkg]
  }
  if (bad) { printf "有套件低於 %s%%\n", min; exit 1 }
}' "$profile" | sort
exit "${PIPESTATUS[0]}"
