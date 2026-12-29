# Mealie for TECHO5

Your [Mealie](https://mealie.io) shopping list, meal plan and recipes on an Echo Show running
[TECHO5](https://github.com/HuskerMinion/techo5), as a TECHO5 add-on (id `techo5-mealie`). It draws a
Mealie page under the Add-ons tab and, if you like, a small card over the clock with tonight's meal.
Tap items off the list while you shop or cook, step through a recipe with floury hands by voice, and
start the step's timer from the screen.

The add-on talks to your Mealie server and to nothing else.

| Shopping | Plan |
|---|---|
| ![The shopping list, grouped by label, in two columns](docs/screenshots/shopping-show8.png) | ![Today and the next days of the meal plan](docs/screenshots/plan-show8.png) |
| **Recipe** | **Cooking** |
| ![A recipe's photo, servings and ingredients](docs/screenshots/recipe-show8.png) | ![A step with the ingredients it uses in bold and its timer running](docs/screenshots/step-show8.png) |
| **Recipes** | |
| ![All recipes with their pictures, the categories beside them](docs/screenshots/recipes-show8.png) | |

The card over the clock, and the same pages on the smaller Echo Show 5:

| Card | Show 5 |
|---|---|
| ![Tonight: Lentil curry, 5 to buy](docs/screenshots/card-show8.png) | ![A cooking step on the Show 5](docs/screenshots/step-show5.png) |

The pictures are drawn by TECHO5's own renderer from made-up data (see [Screenshots](#screenshots)).
TECHO5 v1.6.65 and later draw the page as above; v1.6.64 draws the view chips as a row under the name
bar, as in [these pictures](docs/screenshots/v1.6.64/).

## What it does

- **Shopping**: the list you choose, grouped by Mealie's labels, in two columns on a landscape screen.
  A tap checks an item off at once and saves it to Mealie, with Undo for 5 seconds; if Mealie can't be
  reached, the item comes back with "Couldn't save, try again". With several lists, a chip switches
  between them. An item changed on a phone meanwhile is read again before it is checked, so the change
  is kept.
- **Plan**: today and the next six days, three days at a time (swipe for more); upright, as an agenda.
  A tap on a recipe opens it.
- **Recipes**: every recipe in Mealie by name, with its picture and how long it takes, to open without
  planning it first. The column beside it narrows the list to your favorites or to a category, and
  **Search** has letter keys to find one by its name: the list narrows as you type, and plain letters
  find accented ones ("creme" finds "Crème").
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

- An **Echo Show** (Show 5, Show 8, their 2nd gen, or a Skylight) running TECHO5 **v1.6.64 or later**.
  An Echo Spot has no room for the page, so the add-on draws nothing there; the Dot builds have no
  screen.
- A **Mealie** server, version 2.0 or later (tested with 3.30), that the Show can reach on your network.
- A Mealie **API token**: in Mealie, your user profile, **API Tokens**, create one. The add-on reads the
  household's shopping lists, meal plan and recipes with it, and writes only one thing: an item's
  checked state when you tap it.

## Installing

Once the add-on is listed in TECHO5's add-on catalog: on the device's setup page, **System > Add-ons**,
install **Mealie**. Then open its **Settings**, enter your Mealie address and the token, and press
**Test**. It says "Mealie 3.30.0, signed in" when everything works, or what is wrong (see
[Troubleshooting](#troubleshooting)).

The page is under the **Add-ons** tab of the screen. The card over the clock shows up by itself during
its hours.

## Settings

| Setting | What it does |
|---|---|
| Mealie address | Your Mealie server, for example `http://mealie.lan:9000` or `https://mealie.example.com`. With `http://` the token goes over your network unencrypted, readable by anyone who can watch it: use `https://` where you can. An `https://` address needs a certificate from an authority the device trusts (Let's Encrypt, say): a self-signed certificate, or one from your own authority, is not accepted. |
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
- A sensor, **Mealie shopping list**: the name of the list the page shows, from the first time the
  list is read after the add-on starts (the page opened, or the card's hours).
- The action `esphome.<device>_addon_command` with `addon: techo5-mealie`:

  | `command` | `args` | Reply (JSON text) |
  |---|---|---|
  | `show` | `{"page": "shopping" \| "plan" \| "recipes" \| "today" \| "recipe" \| "cooking", "recipe": "<slug or id>"}` | `{"page": "cooking", "title": "Tomato soup"}` |
  | `step` | `{"step": "next" \| "back" \| "first" \| "overview" \| "timer" \| "<n>"}` | `{"step": 2, "of": 3, "text": "…"}` |

  With `recipes`, `recipe` is words to search the names for (`{"page": "recipes", "recipe": "soup"}`);
  without it, all of them. `today` opens tonight's dinner (or the plan when nothing is planned),
  `cooking` the recipe last cooked. An error fails the action with a short reason (`mealie: unknown page "x"`, …). Read a reply
  with `{{ resp.text | from_json }}`.

Example: open the shopping list on a Show from a script or automation.

```yaml
action: esphome.my_show_addon_command
data:
  addon: techo5-mealie
  command: show
  args: '{"page": "shopping"}'
```

### Voice

The blueprint [techo5_mealie_by_voice.yaml](blueprints/automation/techo5_mealie_by_voice.yaml) makes
the voice commands: "show the Mealie shopping list", "show the meal plan", "what are we cooking today",
"next step", "go to step 3", "repeat the step", "start the step timer" (and German sentences for the
steps). One automation covers every TECHO5 device with the add-on, and the answer comes back on the
device that heard you. Import it in Home Assistant from this URL:

```
https://github.com/nachtschatt3n/techo5-mealie/blob/main/blueprints/automation/techo5_mealie_by_voice.yaml
```

## Troubleshooting

What **Test** on the setup page says, and what to do:

| Test says | What to do |
|---|---|
| add the Mealie address | Enter the address, with `http://` or `https://`. |
| the address: … | The address is not one the add-on can use: it needs `http://` or `https://`, a host, and no user or password in it. |
| not reachable | The Show can't reach that address. Open it from a phone on the same Wi-Fi; check the port, and that a firewall lets the Show through. |
| use the https address | Mealie (or a proxy in front of it) sends `http` to `https`: enter the `https://` address. |
| reachable, but its https certificate is not accepted (a self-signed one never is) | The server's certificate is self-signed, from your own authority, for another name or out of date. Give Mealie (or its proxy) a certificate from a public authority such as Let's Encrypt, or use its `http://` address on your own network (the token then goes unencrypted). |
| Mealie 1.x is too old | The add-on needs Mealie 2.0 or later. |
| Mealie …, reachable: add a token | Create an API token in Mealie and enter it. |
| reachable, but it refused the token | The token is wrong or was deleted in Mealie: create a new one. |
| reachable, but with the token it answers with something else than Mealie (a sign-in page in front of it?) | A proxy with its own sign-in (an SSO gateway) stands in front of Mealie. Let the Show reach Mealie's `/api` without it, or use Mealie's own address on your network. |

On the page:

- **"Mealie isn't reachable"** or **"Offline, as of 14:05"**: the page shows what it read last and tries
  again, after 30 seconds and then up to every 5 minutes. **Retry** tries at once.
- **"Mealie refused the token. Check it on the setup page."**: the token stopped working (deleted, or
  the user changed).
- **The card or "Today" is off by some hours**: set **Time zone** in the settings.
- **A recipe shows a card with its name instead of the photo**: very large photos are read in Mealie's
  smaller size; a photo that can't be read at all keeps that card and is tried again a minute later.
- **Voice commands are not heard**: the blueprint's automation must be on, and the device's add-on
  update entity must be titled "Mealie" (it is, when the add-on is installed from the catalog).

The add-on logs to TECHO5's log for it (stdout): a line per connection, settings change and Mealie
being unreachable or back, and a line when a recipe's picture can't be had. It never contains the
token, the Mealie address or its name: a failure is logged by its kind (`timeout`, `status 404`,
`certificate from an unknown authority`, ...).

## Compatibility

Some of what the page uses was added to TECHO5's add-on screens for this add-on (TECHO5 issue
[#720](https://github.com/HuskerMinion/techo5/issues/720)) and is not in every release. The add-on reads
the device's TECHO5 version when it connects and sends only what that release takes, so nothing is
refused; on an older release that part looks a little different.

| Feature | TECHO5 | Without it |
|---|---|---|
| Back, Next and Start as wide as the native buttons, labels centered ([#862](https://github.com/HuskerMinion/techo5/pull/862)) | v1.6.64 | They are as wide as their words. |
| The view chips (Shopping, Plan, Recipes, Cooking) in the page's name bar ([#861](https://github.com/HuskerMinion/techo5/pull/861)) | v1.6.65 | They lead the page's first row (as in the [v1.6.64 pictures](docs/screenshots/v1.6.64/)). |
| Page dots under a recipe's steps, tapped to go to a step ([#863](https://github.com/HuskerMinion/techo5/pull/863)) | v1.6.65 | Small chips with a dot each. |
| A small servings stepper, as tall as a chip ([#864](https://github.com/HuskerMinion/techo5/pull/864)) | v1.6.65 | The regular stepper, a button tall. |

| | |
|---|---|
| Devices | Echo Show family (32-bit `arm` binary; an `arm64` one for 64-bit boards is built and attested but not tried on one) |
| TECHO5 | v1.6.64 or later |
| Mealie | 2.0 or later (tested with 3.30) |
| Home Assistant | 2024.10 or later for the blueprint |

## Privacy and network

- The add-on connects only to the Mealie address you set: Mealie's version (no token), the shopping
  lists, the meal plan, the recipes (their names, categories and times) and which are your favorites, a
  recipe when it is opened, and recipe photos. It sends Mealie only your token
  and, when you check or uncheck an item, that item.
- It reads the list every 30 seconds, the plan every 5 minutes and the recipes every 10 minutes while the
  page shows them. For the
  card over the clock it reads both during the card's hours only: once when they start, then every
  5 minutes, about 360 requests a day with the default hours from noon to 10 pm. Outside them, and
  with the card off, it reads nothing unless the page is open or Home Assistant sends a command.
  Failures wait 30 seconds, then up to 5 minutes.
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
  Pictures are fetched and decoded one at a time.

## Development

Go 1.27. Releases are built with Go 1.27.4 exactly: go.mod's `toolchain` line names it, CI installs it
and `build.sh` builds with it (Go fetches it when another is installed). So `VERSION=vX.Y.Z ./build.sh`
at a release's tag rebuilds its files byte for byte, and `sha256sum -c SHA256SUMS` checks them.

```sh
make test          # go vet ./... and go test ./...
make release       # ./build.sh: bin/techo5-mealie-arm and -arm64, bin/addon.json, bin/SHA256SUMS
make scenes        # out/addon-scenes: every page scene, as a device would be sent it, from the test fixtures
make manifest      # addon.json checked as a device does (mkcatalog, a tool in go.mod)
make fake          # Linux: the scripted run under techo5-addon-fake (TECHO5=../techo5, a checkout)
```

`go test` covers the Mealie client (errors, timeouts, refused tokens, sign-in pages, redirects, answer
limits, name lookups), the model on a fake clock (polling and backoff, checks and Undo, the plan's days
across time zones, the card's hours across DST changes), the scenes (golden JSON per state, screen and
language, each checked with TECHO5's own `ValidScene`, and byte budgets for recipes in any script), and
the add-on against a recording stand-in for the device and a made-up Mealie (every command, reply and
error, settings, entities, timers, images, reconnects, and what each TECHO5 release is sent). The
fixtures are made up.

CI (`.github/workflows/build.yml`) runs on every push:

- gofmt, `go vet` and `go test -race ./...`;
- every page and card scene at each feature level, read with TECHO5 v1.6.64's own strict decoder and
  `ValidScene` (`test/compat`, a module of its own that pins that release): the levels up to v1.6.64's
  must be taken whole;
- the same scenes read with TECHO5 v1.6.65's decoder: the levels up to that release's (`scene.Next`)
  must be taken whole;
- the release build and `addon.json` checked with `mkcatalog -manifest`;
- on Linux, the scripted session of `test/fake/run.sh` under `techo5-addon-fake` (the device's own
  socket server, scene checks and renderer) against fakemealie, on the Show 5 and the Show 8;
- the screenshots below, as an artifact.

### Screenshots

`test/fake/screenshots.sh` draws the pictures (Linux), against fakemealie's made-up fixtures with the
plan moved to the day it runs, with the page named as the catalog names the add-on. CI draws two sets:

- `docs/screenshots/`, the view chips in the name bar: TECHO5 v1.6.65's `techo5-addon-fake`, told to
  say that version. From the CI artifact's `out/screenshots-next/`.
- `docs/screenshots/v1.6.64/`: TECHO5 v1.6.64's `techo5-addon-fake`, told to say that version. From
  `out/screenshots/`.

To renew them, take the PNGs from the latest run's `fake-<sha>` artifact.

### The TECHO5 module

The add-on's Go code takes TECHO5's add-on API (`pkg/addonapi`) from the TECHO5 v1.6.65 release.
TECHO5's Go module lives in `echod/` and has no module tags, so go.mod names the release's commit
([be4e4739](https://github.com/HuskerMinion/techo5/commit/be4e473938336505d4f94be0302f2024474d5fff)) as
a pseudo-version, and Go fetches it through the public module proxy; there is no `replace`. Only the
API's types come from there: what is sent to a device is chosen by that device's release, as
[Compatibility](#compatibility) says, so v1.6.64 keeps working.

### Releases

Releases are built by CI from a `vX.Y.Z` tag: the two static binaries and `addon.json`, with
`SHA256SUMS` and a build provenance attestation. Check a download with

```sh
sha256sum -c SHA256SUMS
gh attestation verify techo5-mealie-arm --repo nachtschatt3n/techo5-mealie
```

### Layout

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
test/fake             the scripted run and the screenshots under techo5-addon-fake (Linux)
test/compat           the scenes read with TECHO5 v1.6.64's add-on API
blueprints            the Home Assistant voice blueprint
docs/screenshots      the pictures above; v1.6.64/ as v1.6.64 draws them
```

## Credits and license

MIT, see [LICENSE](LICENSE). The Mealie client, the page's rules and its words were first written for a
Meals page in TECHO5 itself (issue [#720](https://github.com/HuskerMinion/techo5/issues/720)) and are
used here under TECHO5's MIT license. Problems with the add-on go to this repository's issues; TECHO5
itself has its own.
