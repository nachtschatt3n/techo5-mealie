# Changelog

## Unreleased

- A **Recipes** view: every recipe in Mealie by name, with its picture and how long it takes, to open
  without planning it first (#1). A column beside it narrows the list to a category or to your
  favorites. Finish and the back gesture return to the list when the recipe was opened from it. A long
  collection is shown 24 recipes at a time. A search by name, on letter keys
  of the page's own, narrows the list as you type. `show` takes `{"page": "recipes"}`, with words to
  search for as `recipe`.

## 1.1.0 (2026-12-06)

For TECHO5 v1.6.65, the first release with #861 (the view chips in the name bar), #863 (the dots block)
and #864 (the small stepper).

- Built against TECHO5 v1.6.65 instead of the commit on the author's fork: go.mod names the release
  (its commit, as a pseudo-version) and the `replace` is gone.
- v1.6.65 and later get the name bar's chips, the page dots and the small servings stepper
  (`scene.Next`); v1.6.64 gets what it got before, and 1.1.0 still needs v1.6.64 or later. 1.0.1 did
  not know v1.6.65 and sent it the v1.6.64 page, with the view chips in a row under the name bar.
- The card is the card on every device: the line card (`"form": "line"`, the card as one line by the
  clock) is not in a TECHO5 release, so its API is not in the module the add-on now builds against.
  1.0.x drew it on a development build that had it; it comes back once a release has it.
- The README's pictures show the page as v1.6.65 draws it, with the view chips in the name bar;
  the v1.6.64 pictures are kept in `docs/screenshots/v1.6.64/`.
- CI reads every scene with v1.6.65's decoder as well as v1.6.64's, and draws both sets of
  pictures.

## 1.0.1 (2026-12-05)

From the catalog review (HuskerMinion/techo5-addons#17).

- The card over the clock reads Mealie only during its hours: once when they start, then the plan and
  the list every 5 minutes. With the default hours (noon to 10 pm) that is about 360 requests a day
  instead of 864 around the clock; with the card off, or outside its hours, nothing is read unless the
  page is open. The page reads what it shows as before. The shopping list sensor gets the list's name
  the first time the list is read after a start.
- A recipe picture that can't be had is logged by the kind of failure only (`timeout`, `status 404`,
  ...), never with its address, which is the Mealie server's. The Mealie client's failures now also
  tell certificate problems apart.
- **Test** says when an `https://` server's certificate is not accepted (self-signed, from your own
  authority, for another name or out of date) instead of "not reachable". The README says that
  `http://` sends the token unencrypted and that a self-signed certificate is not accepted; the
  address setting's label says it too.
- Releases are built with Go 1.27.4 exactly (go.mod's `toolchain` line, CI and `build.sh`), so a
  rebuild at the tag gives the same bytes. 1.0.0 was built with it too.
- Still built against the TECHO5 fork commit 1.0.0 named (see the README): #861, #863 and #864 are not
  in a TECHO5 release yet.

## 1.0.0 (2026-12-05)

The first release, as `techo5-mealie`.

- Shopping: the chosen Mealie list grouped by label, in two columns on a landscape screen; a tap checks
  an item and saves it, with Undo; a chip switches lists.
- Plan: today and the next six days; a tap opens the recipe.
- Cooking: overview with photo, servings and ingredients; a page per step with the ingredients it uses,
  timer buttons from the step's text (English and German), Back and Next; the screen stays on while
  cooking.
- A card over the clock with tonight's meal and how many things are left to buy, by default from noon
  to 10 pm (settings `card_from`, `card_until`).
- Home Assistant: the `show` and `step` commands, a keep-awake switch and a shopping list sensor; a
  voice blueprint.
- Settings: Mealie address and token (with Test), shopping list, keep awake, the card and its hours,
  time zone, 12- or 24-hour clock.
- Sends each TECHO5 release only what it takes: v1.6.64's centered wide labels; the #720 additions not
  yet released (name bar chips, page dots, small stepper, line card) only to a build that has them.
- Built against TECHO5's add-on API from a commit on the author's TECHO5 fork that has the #720 pull
  requests (see the README); the next release drops that once a TECHO5 release has them.
