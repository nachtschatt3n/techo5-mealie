# Mealie for TECHO5

Your [Mealie](https://mealie.io) shopping list, meal plan and recipes on an Echo Show running
[TECHO5](https://github.com/HuskerMinion/techo5), as a TECHO5 add-on (id `techo5-mealie`). It draws a page
under the Add-ons tab and, if you like, a small card over the clock with tonight's meal. Tap items off the list
while you shop or cook, step through a recipe with floury hands by voice, and start the step's timer
from the screen.

The add-on talks to your Mealie server and to nothing else.

## What it does

- **Shopping**: the list you choose, grouped by Mealie's labels, in two columns on a landscape screen.
  A tap checks an item off at once and saves it to Mealie, with Undo for 5 seconds; if Mealie can't be
  reached, the item comes back with "Couldn't save, try again". With several lists, a chip switches
  between them. An item changed on a phone meanwhile is read again before it is checked.
- **Plan**: today and the next six days, three days at a time (swipe for more); upright, as an agenda.
  A tap on a recipe opens it.
- **Cooking**: an overview with the photo, the servings (− and +, the amounts scale with them) and the
  ingredients; then one page per step, with the ingredients that step uses in bold, a timer button for
  each time the step names ("simmer for 10 minutes"; English and German), Back and Next. The screen
  stays on while you cook (up to 3 hours after the last touch or step), unless you turn that off.
- **Card over the clock**: "Tonight: Lentil curry" and how many things are left to buy. By default only
  from noon to 10 pm; a tap opens the page. Swiped away, it comes back when what it says changes, or
  when its hours start again the next day.
- **Home Assistant**: one action and two entities per device (below), and a voice blueprint.
- **Languages**: English and German, following the device's screen language.

## What you need

- An **Echo Show** running TECHO5 **v1.6.64 or later**. On an Echo Spot it draws nothing, and the Dot
  builds have no screen.
- A **Mealie** server, version 2.0 or later (tested with 3.30), that the Show can reach on your network.
- A Mealie **API token**: in Mealie, your user profile, **API Tokens**, create one. The add-on reads the
  household's shopping lists, meal plan and recipes with it, and writes only one thing: an item's
  checked state when you tap it.

## Installing

On the device's setup page, **System > Add-ons**, install **Mealie**. Then open its **Settings**, enter
your Mealie address and the token, and press **Test**: it says "Mealie 3.30.0, signed in", or what is
wrong ("reachable, but it refused the token", …).

## Settings

| Setting | What it does |
|---|---|
| Mealie address | Your Mealie server, for example `http://mealie.lan:9000` or `https://mealie.example.com`. |
| API token | The token from your Mealie profile. Stored on the device, shown to no one. |
| Shopping list | The list to show, by its name (or id). Empty: the first one. |
| Keep the screen on while cooking | On by default. Also a switch in Home Assistant. |
| Show tonight's meal on the clock | The card over the clock. On by default. |
| Show it from / until | The card's hours, whole hours in local time. Empty: 12 and 22. The same hour twice: all day. A *from* after the *until* runs over midnight. |
| Time zone | An IANA name such as `America/Chicago`, for "today" and the card's hours. Empty: the device's. Set it if the card or the plan's "today" is off by some hours. |
| Clock | `auto` (24-hour, unless the screen's language names a 12-hour region such as en-US), `24h` or `12h`. |

## Home Assistant

The add-on adds these to the device in Home Assistant:

- A switch, **Mealie keep the screen on**: the keep-awake setting.
- A sensor, **Mealie shopping list**: the name of the list the page shows.
- The action `esphome.<device>_addon_command` with `addon: techo5-mealie`:

  | `command` | `args` | Reply (JSON text) |
  |---|---|---|
  | `show` | `{"page": "shopping" \| "plan" \| "today" \| "recipe" \| "cooking", "recipe": "<slug or id>"}` | `{"page": "cooking", "title": "Tomato soup"}` |
  | `step` | `{"step": "next" \| "back" \| "first" \| "overview" \| "timer" \| "<n>"}` | `{"step": 2, "of": 3, "text": "…"}` |

  An error fails the action with a short reason (`mealie: unknown page "x"`, …). Read a reply with
  `{{ resp.text | from_json }}`.

The blueprint [techo5_mealie_by_voice.yaml](blueprints/automation/techo5_mealie_by_voice.yaml) makes the
voice commands: "show the Mealie shopping list", "show the meal plan", "what are we cooking today",
"next step", "go to step 3", "repeat the step", "start the step timer" (and German sentences for the
steps). It answers on the device that heard you. Import it in Home Assistant from this URL:

```
https://github.com/nachtschatt3n/techo5-mealie/blob/main/blueprints/automation/techo5_mealie_by_voice.yaml
```

## Newer TECHO5 features

Some of what the page uses was added to TECHO5's add-on screens for this add-on (TECHO5 issue #720) and
is not in every release. The add-on reads the device's TECHO5 version when it connects and sends only
what that release takes, so nothing is refused; on an older release that part looks a little different.

| Feature | TECHO5 | Without it |
|---|---|---|
| Back, Next and Start as wide as the native buttons, labels centered (#862) | v1.6.64 | They are as wide as their words. |
| The view chips (Shopping, Plan, Cooking) in the page's name bar (#861) | not released yet | They lead the page's first row. |
| Page dots under a recipe's steps, tapped to go to a step (#863) | not released yet | Small chips with a dot each. |
| A small servings stepper, as tall as a chip (#864) | not released yet | The regular stepper, a button tall. |
| The card as one line by the clock (`"form": "line"`) | not released yet | The regular card along the foot of the clock. |

## Privacy and network

- The add-on connects only to the Mealie address you set: Mealie's version (no token), the shopping
  lists, the meal plan, a recipe when it is opened, and recipe photos. It sends Mealie only your token
  and, when you check or uncheck an item, that item.
- It reads the list every 30 seconds and the plan every 5 minutes while the page shows them, and both
  every 5 minutes while the card over the clock is on. Failures wait 30 seconds, then up to 5 minutes.
- Nothing is sent anywhere else: no telemetry, no update checks, no code downloaded at run time. It
  listens on no port and runs as its own user, not root.
- It does not use the microphones or read anything from Home Assistant; Home Assistant reaches it only
  through the action and the entities above. The step timers it starts are the device's own timers.

## Storage and memory

- Settings (address, token, list and the rest) are kept by TECHO5 with the add-on's other files.
- The add-on itself writes one small file, `prefs.json` (under 100 bytes), to its state folder, and only
  when the keep-awake switch is changed from Home Assistant. Photos are prepared in memory and handed to
  the device; nothing is cached on the flash.
- It logs to stdout: a line when it connects, when settings change and when Mealie can't be reached,
  a few KB a day in normal use (TECHO5 caps the log at 256 KB).
- Memory: about 10 to 16 MB in use, held under 32 MB by Go's memory limit; the manifest asks for 48 MB.

## Building and testing

Go 1.27.

```sh
make test          # go vet ./... and go test ./...
make release       # ./build.sh: bin/techo5-mealie-arm and -arm64, bin/addon.json, bin/SHA256SUMS
make scenes        # out/addon-scenes: every page scene, as a device would be sent it, from the test fixtures
make manifest      # addon.json checked as a device does (TECHO5=../techo5, a checkout of TECHO5)
```

`go test` covers the Mealie client, the model on a fake clock, the scenes (golden JSON per state, screen
and language, each checked with TECHO5's own `ValidScene`), and the add-on against a recording stand-in
for the device and a made-up Mealie (every command, reply and error, settings, entities, timers,
images, and what each TECHO5 release is sent). The fixtures are made up.

On Linux, `make fake` runs a scripted session against TECHO5's `techo5-addon-fake` (the device's own
socket server and renderer) and writes screenshots to `out/fake`.

**A dependency to know about:** the add-on's Go code takes TECHO5's add-on API (`pkg/addonapi`) not from a
TECHO5 release but from a commit on the author's TECHO5 fork,
[nachtschatt3n/techo5@17637076](https://github.com/nachtschatt3n/techo5/commit/17637076a841): v1.6.63 with
the #720 pull requests (#861 to #864 and the line card) on top. go.mod names it with a `replace`, and Go
fetches it through the public module proxy like any other module, so a build needs nothing local. Only
the API's types come from there: what is sent to a device is chosen by that device's release, as the
table above says. Once a TECHO5 release has those pull requests, the `replace` goes and go.mod names the
release.

Releases are built by CI from a `vX.Y.Z` tag (`.github/workflows/build.yml`): the two static binaries
and `addon.json`, with `SHA256SUMS` and a build provenance attestation. Check a download with
`sha256sum -c SHA256SUMS` and
`gh attestation verify techo5-mealie-arm --repo nachtschatt3n/techo5-mealie`.

## Layout

```
addon.json            the manifest
build.sh              the release build
cmd/techo5-mealie     the add-on: dial the device, run, dial again
cmd/fakemealie        a made-up Mealie on the test fixtures
cmd/scenedump         the page scenes per view and screen
internal/mealie       the Mealie client
internal/model        all state and rules, no I/O, clock injected
internal/scene        the pages and the card: model snapshot to add-on API blocks, and patches
internal/images       fetch, crop and scale a photo to a JPEG for the device
internal/app          the event loop: fetches, writes, commands, settings, entities, timers
internal/text         the words, English and German
internal/hosttest     a recording stand-in for the device, checking what it is sent as the device does
test/parity/fixtures  made-up Mealie answers the tests and scenes are built from
test/fake             the scripted run under techo5-addon-fake (Linux)
blueprints            the Home Assistant voice blueprint
```

## Credits and license

MIT, see [LICENSE](LICENSE). The Mealie client, the page's rules and its words were first written for a
Meals page in TECHO5 itself (issue #720) and are used here under TECHO5's MIT license. Problems with
the add-on go to this repository's issues; TECHO5 itself has its own.
