#!/usr/bin/env bash
# 逐套件檢查測試涵蓋率，任何套件低於門檻就以非 0 結束。
#   用法：tools/check_coverage.sh [還沒補滿的套件至少要到百分之幾，預設 95]
# 需要 L1JGO_TEST_DSN（PostgreSQL），否則資料庫測試會被略過，涵蓋率會偏低。
# 每個套件都要 100%；還沒補滿的列在 behind，補滿一個就拿掉一個。
# cmd/* 是啟動程式，不計入；沒有測試檔的套件也不計。
set -euo pipefail

behind="handler system"

threshold="${1:-95}"
profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT

if [ -z "${L1JGO_TEST_DSN:-}" ]; then
  echo "警告：未設定 L1JGO_TEST_DSN，資料庫測試會被略過，涵蓋率可能不足" >&2
fi

go test ./internal/... -count=1 -coverprofile="$profile"

awk -v min="$threshold" -v behind="$behind" '
BEGIN { n = split(behind, names, " "); for (i = 1; i <= n; i++) late[names[i]] = 1 }
NR == 1 { next }
{
  split($1, loc, ":")
  file = loc[1]
  sub(/\/[^\/]+$/, "", file)
  total[file] += $2
  if ($3 > 0) covered[file] += $2
  else if ($2 > 0) missed[file] = missed[file] "       沒跑到 " $1 "\n"
}
END {
  bad = 0
  for (pkg in total) {
    pct = covered[pkg] * 100 / total[pkg]
    name = pkg
    sub(/^.*\/internal\//, "", name)
    mark = "ok  "
    if (pct < min || !(name in late) && covered[pkg] < total[pkg]) { mark = "FAIL"; bad = 1 }
    printf "%s %-60s %6.2f%%  (%d/%d)\n", mark, pkg, pct, covered[pkg], total[pkg]
    if (!(name in late)) printf "%s", missed[pkg] | "sort >&2"
  }
  if (bad) { printf "有套件低於 %s%%，或應該 100%% 的套件沒有補滿\n", min; exit 1 }
}' "$profile" | sort
exit "${PIPESTATUS[0]}"
