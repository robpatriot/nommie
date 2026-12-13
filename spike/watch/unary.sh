#!/usr/bin/env bash
# Posts {} to GetMe every 100 ms and prints, for each call:
#   <epoch ms> <trace id> <HTTP status>
# Signed out, 401 still shows that a backend answered; 502 or 503 that none
# did. Each call carries its own X-Trace-Id, which the server's request line
# repeats, so a call can be matched to the task that answered it.
#
#   ./unary.sh [seconds]     (default 120)
set -u
seconds=${1:-120}
end=$(($(date +%s) + seconds))
while (($(date +%s) < end)); do
  trace=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
  start=$(date +%s%3N)
  status=$(curl -sk -o /dev/null -w '%{http_code}' --max-time 5 \
    -H 'Content-Type: application/json' -H "X-Trace-Id: $trace" -d '{}' \
    https://localhost:8443/api/nommie.v1.UserService/GetMe)
  echo "$start $trace $status"
  # Every 100 ms from one start to the next, as far as the call allows.
  left=$((100 - ($(date +%s%3N) - start)))
  ((left > 0)) && sleep "0.$(printf '%03d' "$left")"
done
