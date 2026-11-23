#!/usr/bin/env bash
# Runs the same lending scenario against every service started by `make up`.
# Usage: scripts/smoke.sh [base-url ...]  (default: all four services)
set -euo pipefail

urls=("$@")
if [ ${#urls[@]} -eq 0 ]; then
  urls=(http://localhost:8081 http://localhost:8082 http://localhost:8083 http://localhost:8084)
fi

fail() { echo "FAIL: $*" >&2; exit 1; }

# request METHOD URL [BODY] -> prints "<status> <body>"
request() {
  local out
  out=$(curl -sS -X "$1" -H 'Content-Type: application/json' ${3:+-d "$3"} -w '\n%{http_code}' "$2")
  echo "$(tail -n1 <<<"$out") $(sed '$d' <<<"$out")"
}

expect() { # expect STATUS METHOD URL [BODY] -> prints the body
  local res
  res=$(request "$2" "$3" "${4:-}")
  [ "${res%% *}" = "$1" ] || fail "$2 $3 -> ${res}, want $1"
  echo "${res#* }"
}

# eventually STATUS URL PATTERN: retry a GET until it matches (the CQRS read model lags by one poll).
eventually() {
  local res
  for _ in $(seq 1 50); do
    res=$(request GET "$2")
    if [ "${res%% *}" = "$1" ] && grep -q "$3" <<<"$res"; then
      echo "${res#* }"
      return
    fi
    sleep 0.1
  done
  fail "GET $2 -> ${res}, want $1 matching $3"
}

id_of() { sed -n 's/.*"id":"\([^"]*\)".*/\1/p' <<<"$1" | head -n1; }

for base in "${urls[@]}"; do
  for _ in $(seq 1 60); do
    curl -fsS "$base/healthz" >/dev/null 2>&1 && break
    sleep 1
  done
  expect 200 GET "$base/healthz" >/dev/null

  member=$(id_of "$(expect 201 POST "$base/members" '{"name":"Ada Lovelace"}')")
  book=$(id_of "$(expect 201 POST "$base/books" '{"title":"Dune","author":"Frank Herbert"}')")
  eventually 200 "$base/members/$member" '"active_loans":0' >/dev/null
  eventually 200 "$base/books/$book" '"available":true' >/dev/null

  loan=$(id_of "$(expect 201 POST "$base/loans" "{\"member_id\":\"$member\",\"book_id\":\"$book\"}")")
  expect 409 POST "$base/loans" "{\"member_id\":\"$member\",\"book_id\":\"$book\"}" >/dev/null
  eventually 200 "$base/books/$book" '"available":false' >/dev/null

  expect 400 POST "$base/members" '{"name":""}' >/dev/null
  expect 404 GET "$base/members/00000000-0000-0000-0000-000000000000" >/dev/null

  res=$(request POST "$base/loans/$loan/return")
  case "${res%% *}" in 200 | 204) ;; *) fail "return -> $res" ;; esac
  expect 409 POST "$base/loans/$loan/return" >/dev/null
  eventually 200 "$base/members/$member/loans" '"returned_at"' >/dev/null
  eventually 200 "$base/books/$book" '"available":true' >/dev/null

  echo "ok   $base"
done
