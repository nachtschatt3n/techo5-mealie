#!/usr/bin/env bash
# The README's pictures: the add-on's page and card drawn by TECHO5's own renderer under
# techo5-addon-fake, against fakemealie's made-up fixtures, on the Show 5 and the Show 8. Linux only, as
# run.sh. CI runs it with a TECHO5 release's checkout (see .github/workflows/build.yml), with the fake
# telling the add-on that release's version and naming the page as the catalog names the add-on, so the
# pictures are what an owner on that release sees.
#
#   TECHO5=../techo5 OUT=out/screenshots test/fake/screenshots.sh
#
# NO_LINE_CARD=1 is for a development build without the line card, whose fake says no release (the
# add-on then sends every feature): its first card is refused for its "form", and the add-on, as it
# does on a device, sends the card again as the card. That one refusal is then expected, not a failure.
#
# Writes $OUT/{shopping,plan,recipe,step,card}-{show5,show8}.png.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
TECHO5=${TECHO5:-$ROOT/../techo5}
OUT=${OUT:-$ROOT/out/screenshots}
[ "$(uname -s)" = Linux ] || { echo "screenshots.sh: Linux only" >&2; exit 2; }
mkdir -p "$OUT"
[ -x "$ROOT/dist/amd64/techo5-mealie" ] && [ -x "$ROOT/dist/amd64/fakemealie" ] || (cd "$ROOT" && make build-amd64)
(cd "$TECHO5/echod" && go build -o "$OUT/techo5-addon-fake" ./cmd/techo5-addon-fake)

# The card all day, in UTC as fakemealie's today is, so the pictures don't depend on the hour.
cat > "$OUT/values.json" <<'JSON'
{"address":"http://127.0.0.1:9925","token":"fixture-token","keep_awake":true,"card":true,
 "card_from":12,"card_until":12,"time_zone":"UTC","clock":"24h"}
JSON

"$ROOT/dist/amd64/fakemealie" -addr 127.0.0.1:9925 -today now > "$OUT/fakemealie.log" 2>&1 &
FM=$!
trap 'kill $FM 2>/dev/null || true' EXIT
sleep 1

for s in show5 show8; do
  live="$OUT/live-$s.png"
  shot() { sleep "$1"; cp "$live" "$OUT/$2-$s.png"; }
  session() {
    sleep 3; echo tile;              shot 3 shopping
    echo 'touch view_plan';          shot 3 plan
    echo 'touch plan_3';             shot 4 recipe    # today's dinner, Lentil curry, with its photo
    echo 'touch next'; sleep 2
    echo 'touch next'; sleep 2       # step 2, "Simmer", with its timer
    echo 'touch timer_0';            shot 3 step
    cp "${live%.png}-card.png" "$OUT/card-$s.png"
    echo quit
  }
  session | "$OUT/techo5-addon-fake" -manifest "$ROOT/addon.json" -settings "$OUT/values.json" \
      -png "$live" -size "$s" -- "$ROOT/dist/amd64/techo5-mealie" > "$OUT/fake-$s.log" 2>&1 || true
  grep -qE 'touch takes the id|change takes' "$OUT/fake-$s.log" && { echo "FAIL: $s: a tap on an id the page does not have" >&2; exit 1; }
  bad=$(grep -iE 'refused|too_large|could not be drawn' "$OUT/fake-$s.log" || true)
  if [ "${NO_LINE_CARD:-}" = 1 ]; then
    grep -qF 'mealie: the device does not take a line card' "$OUT/fake-$s.log" || { echo "FAIL: $s: NO_LINE_CARD=1, but the add-on did not fall back to the card" >&2; exit 1; }
    bad=$(printf '%s\n' "$bad" | grep -vE 'unknown field \\?"form\\?"|does not take a line card' || true)
  fi
  [ -z "$bad" ] || { echo "FAIL: $s: $(printf '%s\n' "$bad" | head -3)" >&2; exit 1; }
  for v in shopping plan recipe step card; do
    [ -s "$OUT/$v-$s.png" ] || { echo "FAIL: $s: no $v picture" >&2; exit 1; }
  done
  rm -f "$live" "${live%.png}-card.png"
  echo "ok: $s"
done
ls -l "$OUT"/*.png
