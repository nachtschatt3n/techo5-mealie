# Changelog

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
