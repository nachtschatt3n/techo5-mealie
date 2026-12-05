#!/usr/bin/env bash
# A scripted session of the Mealie add-on under techo5-addon-fake (design §3.5): the device's own socket
# server, scene checks and renderer, against fakemealie, on the Show 5 and the Show 8. Linux only: the
# fake imports the display package (linux-only gpu) and its socket checks SO_PEERCRED.
#
#   make fake                    # builds dist/amd64/{techo5-mealie,fakemealie}, then runs this
#   TECHO5=../techo5 OUT=out/fake test/fake/run.sh
#
# Writes $OUT/fake-<size>.png (and -card.png), $OUT/fake-<size>.log, $OUT/fake-<size>-scene.json and
# $OUT/fakemealie.log, and fails on a missing reply, a wrong request log, or a refused request.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
TECHO5=${TECHO5:-$ROOT/../techo5}
OUT=${OUT:-$ROOT/out/fake}
[ "$(uname -s)" = Linux ] || { echo "run.sh: Linux only (techo5-addon-fake does not build or serve on $(uname -s))" >&2; exit 2; }
mkdir -p "$OUT"
rm -f "$OUT/fakemealie.log"
[ -x "$ROOT/dist/amd64/techo5-mealie" ] && [ -x "$ROOT/dist/amd64/fakemealie" ] || (cd "$ROOT" && make build-amd64)
(cd "$TECHO5/echod" && go build -o "$OUT/techo5-addon-fake" ./cmd/techo5-addon-fake)

fail() { echo "FAIL: $*" >&2; exit 1; }

# The session: what a cook taps and Home Assistant asks, with time for the add-on between.
session() {
  sleep 3; echo tile                                  # page up: Shopping
  sleep 2; echo 'touch item_dc4c8601ec8c'             # 2 onions (Mealie id a: model.ItemKey) checked: PUT, Undo shown
  sleep 1; echo 'touch undo'                          # unchecked again: the second PUT
  sleep 2; echo 'touch done_fold'
  sleep 1; echo 'touch list_next'                     # Party
  sleep 2; echo 'touch view_plan'
  sleep 2; echo 'swipe left'; sleep 1; echo 'swipe right'; sleep 1; echo 'swipe right'   # Tomorrow, Today, This week
  sleep 1; echo 'swipe left'
  sleep 1; echo 'touch plan_3'                        # Today's dinner, Lentil curry
  sleep 2; echo 'change servings 6'
  sleep 1; echo 'touch next'; sleep 1; echo 'touch next'   # step 2, "Simmer", 20-25 Min.
  sleep 1; echo 'touch timer_0'
  sleep 1; echo calls
  sleep 1; echo 'command step {"step":"timer"}'       # already running
  sleep 1; echo 'command step {"step":"9"}'           # not in this recipe
  sleep 1; echo 'command show {"page":"today"}'       # Lentil curry again, kept at its step
  sleep 2; echo back                                  # a step back
  sleep 1; echo 'change step_dots 0'                  # the page dots: step 1
  for _ in 1 2 3 4; do sleep 1; echo 'touch next'; done   # 1, 2, 3, Finish: Plan
  sleep 1; echo 'command show {"page":"bogus"}'
  sleep 1; echo 'settings {"address":"http://127.0.0.1:9925","token":"fixture-token","keep_awake":true,"card":true}'
  sleep 1; echo 'test {"address":"http://127.0.0.1:9925","token":""}'
  sleep 2; echo 'scene page'
  sleep 1; echo quit
}

# Appending, so that emptying the log for each screen below leaves no gap where it wrote last.
"$ROOT/dist/amd64/fakemealie" -addr 127.0.0.1:9925 -today now >> "$OUT/fakemealie.log" 2>&1 &
FM=$!
trap 'kill $FM 2>/dev/null || true' EXIT
sleep 1

for s in show5 show8; do
  : > "$OUT/fakemealie.log"
  session | "$OUT/techo5-addon-fake" -manifest "$ROOT/addon.json" -settings "$ROOT/test/fake/values.json" \
      -png "$OUT/fake-$s.png" -size "$s" -- "$ROOT/dist/amd64/techo5-mealie" > "$OUT/fake-$s.log" 2>&1 || true
  log="$OUT/fake-$s.log"
  for want in \
      "mealie: this step's timer is already running" \
      "mealie: step 9 is not in this recipe, which has 3" \
      'mealie: unknown page' \
      '"page":"cooking","title":"Lentil curry"' \
      'Mealie 3.30.0, signed in' \
      'Simmer'; do
    # The fake may print a reply's JSON text escaped ({\"page\":...}): compare without backslashes.
    tr -d '\\' < "$log" | grep -qF -- "$want" || fail "$s: the log lacks: $want"
  done
  grep -qE 'touch takes the id|change takes' "$log" && fail "$s: a tap on an id the page does not have: $(grep -B1 -E 'touch takes the id|change takes' "$log" | head -4)"
  grep -qiE 'refused|too_large' "$log" && fail "$s: a request was refused: $(grep -iE 'refused|too_large' "$log" | head -3)"
  puts=$(grep -c 'PUT /api/households/shopping/items' "$OUT/fakemealie.log" || true)
  [ "$puts" = 2 ] || fail "$s: $puts item PUTs, want 2 (the check and the undo)"
  grep 'PUT /api/households/shopping/items' "$OUT/fakemealie.log" | head -1 | grep -qF '"id":"a"' || fail "$s: the first PUT is not 2 onions"
  grep 'PUT /api/households/shopping/items' "$OUT/fakemealie.log" | head -1 | grep -qF '"checked":true' || fail "$s: the first PUT does not check"
  grep 'PUT /api/households/shopping/items' "$OUT/fakemealie.log" | head -1 | grep -qF '"extras":{"keep":"me"}' || fail "$s: the PUT dropped fields"
  # The scene the fake printed for "scene page", for the render harness.
  sed -n '/^{/,/^}/p' "$log" > "$OUT/fake-$s-scene.json" || true
  cp "$OUT/fakemealie.log" "$OUT/fakemealie-$s.log"
  echo "ok: $s ($OUT/fake-$s.png)"
done
