#!/usr/bin/env bash
# Shadow parity check for SearchService (.NET) vs search-service-go.
#
# Usage:
#   scripts/compare-search.sh
#   BASE_URL=http://localhost:7002 SHADOW_URL=http://localhost:7009 scripts/compare-search.sh
#
# Notes:
#  - Responses are compared byte-for-byte.
#  - For meaningful diffs both services should see identical documents. Use the
#    same Mongo database (separate service instances/ports) or clone SearchDb
#    into SearchDbShadow before running.
#  - Text-score ties are resolved by physical document order; two databases can
#    return tied documents in a different order without a semantic difference.
set -uo pipefail

BASE_URL="${BASE_URL:-http://localhost:7002}"
SHADOW_URL="${SHADOW_URL:-http://localhost:7009}"

queries=(
  ""
  "?pageSize=2"
  "?pageSize=100"
  "?pageNumber=2&pageSize=4"
  "?pageNumber=3&pageSize=4&orderBy=New"
  "?pageNumber=99&pageSize=4"
  "?searchTerm=audi&pageSize=100"
  "?searchTerm=ford&pageSize=100"
  "?searchTerm=zzzzzz"
  "?searchTerm=audi&orderBy=Mileage&pageSize=100"
  "?searchTerm=audi&seller=bob&pageSize=100"
  "?filterBy=Finished&pageSize=100"
  "?filterBy=EndingSoon&pageSize=100"
  "?filterBy=finished&pageSize=100"
  "?filterBy=endingSoon&pageSize=100"
  "?orderBy=Make&pageSize=100"
  "?orderBy=Color&pageSize=100"
  "?orderBy=Mileage&pageSize=100"
  "?orderBy=Model&pageSize=100"
  "?orderBy=New&pageSize=100"
  "?orderBy=new&pageSize=100"
  "?orderBy=SoldAmount&pageSize=100"
  "?seller=bob&pageSize=100"
  "?winner=tom&pageSize=100"
  "?seller=bob&orderBy=Mileage&pageSize=2"
)

fail=0
for q in "${queries[@]}"; do
  base=$(curl -fsS "$BASE_URL/api/search$q") || { echo "ERROR base   $q"; fail=$((fail+1)); continue; }
  shadow=$(curl -fsS "$SHADOW_URL/api/search$q") || { echo "ERROR shadow $q"; fail=$((fail+1)); continue; }

  if [[ "$base" == "$shadow" ]]; then
    echo "OK   ${q:-<default>}"
  else
    echo "DIFF ${q:-<default>}"
    echo "  base:   ${base:0:300}"
    echo "  shadow: ${shadow:0:300}"
    fail=$((fail+1))
  fi
done

echo "----"
echo "diffs=$fail/${#queries[@]}"
[[ $fail -eq 0 ]]
