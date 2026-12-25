# Quartermaster design system

The visual system of the web UI in `ui-svelte/`. The source of truth is `ui-svelte/src/index.css`
(tokens and shared classes). This file says what those tokens are FOR and which rules are
deliberate, so a change can be judged against intent instead of against generic taste.
Implementation gotchas (zoom, `h-screen`, popups) live in `ui-svelte/CLAUDE.md`.

## What the product is

A local inference engine with two faces, one bundle:

- **Dashboard**: one person running models on their own graphics card. What is running, what fits,
  what a model will take, what was asked.
- **Playground**: a chat with rooms beside it (pictures, video, voice, music, 3D, transcription,
  decisions), one account per person.

They are siblings: the same side menu, page header, tones and controls. Both run in a browser tab
and in a frameless native window, at a user-chosen interface scale, in dark and light. Often on a
LAN box with no internet: nothing may fetch at runtime (fonts are bundled).

## Principles

1. **Calm.** Two tones and space do the separating. No outline around a thing its tone already
   shows, no rule between things a gap already splits, no box inside a box.
2. **Bars show amounts, LEDs show activity.** Memory is always a segmented bar with its numbers. Lit
   dots always mean "something is happening" (or, at rest, "this is where it happens"). Never dots
   for an amount, never an animated bar for activity.
3. **Every number carries its unit** (`17.6 GB`, `58 tokens/s`, `34k of 100k`), at every width.
4. **The engine's own names.** A setting or a measurement is called what llama.cpp (or sd.cpp, Strata)
   calls it: Parallel slots, KV cache, prompt processing. Whoever looks for it knows that word, and it
   is what the documentation and the log use. What it means goes in the tooltip on the name, with the
   flag and what happens when it is unset; never in a friendlier name, never in a line under the row.
5. **Colour means state, never decoration.** Orange is "active, or yours to press". Everything else
   is a neutral.
6. **Details beside, not on top.** Picking a row fills the panel at the right. A dialog is for a
   confirmation or a long text, not for looking at something.
7. **Stable layout.** Readouts render from the first frame with a `-`; widths are reserved; signal
   state with the value's colour, not with opacity on the group.
8. **One component per job.** Shared classes and components exist for buttons, segmented controls,
   selects, sliders, bars, page headers. Use them; do not hand-roll a lookalike.

## Themes

Switched by `data-theme` on the root; neither is a derived copy of the other.

| | Dark | Light |
|---|---|---|
| Page and frame | `#1a1a1b` | white |
| Block (`surface`) | `#242425` | `#f4f3f1` |
| Accent (`primary`) | `#ff6a2b` | `#d04a08` |

The frame (top row, side menu) is the page's own tone: one plane, nothing drawn between them in
the playground, one hairline beside the menu on the dashboard.

## Colour tokens

Always tokens (`bg-surface`, `text-txtsecondary`, ...), never Tailwind palette colours: tokens are
re-tuned per theme, the palette is not.

| Token | Use |
|---|---|
| `background`, `chrome`, `rail` | the page and its frame, all one tone |
| `surface` | a block standing on the page: composer, message, menu, card |
| `surface-2` | a block inside a block, and popups |
| `sel` | resting fill of a plain button, a chosen segment, an empty track |
| `side`, `side-page` | the column down the side of a dialog; the variants beside a model's parameters. A list you pick from never shares the tone of what it opens |
| `field` | a text field or dropdown. See-through, so it works on the page and on a block |
| `secondary` | hover and chosen rows, see-through like `field` |
| `txtmain` / `txtsecondary` | content / labels, units, second lines |
| `primary` (+ `-hover`, `-active`) | the main action, a live thing |
| `success`, `warning`, `error`, `info` | status only |
| `seg-model`, `seg-talk`, `seg-work`, `seg-other` | the parts of a memory bar: model, conversation, working space, other |
| `cat-*` | model kinds, for the few places that need to tell them apart |
| `card-border`, `card-border-inner` | the edge of something that floats; a rule where a gap cannot do it |

`btn-border`, `composer-border` and `composer-ring` are transparent on purpose: the hooks stay, the
lines are gone.

## Typography

- **Figtree** for everything a person reads, numbers included (`body` sets `tabular-nums`).
- **JetBrains Mono** only for text that is copied or compared character by character: launch
  commands, flags, log lines, paths, addresses. Not a model's name, not `15.7 GB`.

| Token | Size | Use |
|---|---|---|
| `text-micro` | 12px | the floor |
| `text-label` | 13px | labels, hints, second lines, small buttons |
| `text-sm` | 14px | controls, table rows |
| `text-[0.9375rem]` | 15px | chat text, live status lines |
| `h1` | 18px | a page's name; `h2` 16px a section's |

Sentence case everywhere. No uppercase labels, no letter spacing.

## Spacing and shape

- Radius: `rounded-md` 10px rows and small blocks, `rounded-xl` 20px fields, cards and popups,
  1.375rem messages and dialogs, 1.75rem the composer. Buttons, chips and segments are pills.
- Side menu rows are 35px (44px on a phone); a page's first row is `PageTop`, its tabs `PageTabs`,
  its body `Split` (main column, details at the right, stacked when narrow).

## Components (shared classes in `index.css`)

| Class | When |
|---|---|
| `.btn` | the plain button: a filled pill, no outline |
| `.btn--primary` | the one main action in a view |
| `.btn--primary-outline` | a tinted fill (the name is history): the one affirmative verb in a row of plain buttons |
| `.btn--ghost`, `.btn--quiet` | no fill until hovered; quiet is for per-row actions in a long list |
| `.btn--sm`, `.btn--icon` | small; glyph only |
| `.btn--danger` | filled red: ONLY the confirm half of an irreversible pair |
| `.btn--danger-outline` | red text: a destructive action reachable from everywhere |
| `.btn--danger-hover` | plain until hovered: removing one row's item |

Variant hovers are written `:hover:not(:disabled)`.

- `.seg`: one of a few. `.chip-toggle`: any of several. `.icon-btn`: a glyph in a row.
- `Toggle`: every yes/no. Tick boxes only for picking N of M.
- `Select` (`bare` = a word with a chevron, for a row of buttons), `Combobox`, `MultiCombobox`: the
  only dropdowns, sharing `.qm-popup*`. Never a native `<datalist>` (ignores theme and zoom).
- `KnobSlider`: the number is the knob. A tick marks where the card is full; past it the track is red.
- `MemoryBar`, `PlanBars`, `CardStage`: amounts, one bar per graphics card.
- `Dialog`: the one dialog frame. `SettingGroup` + `SettingRow`: a setting is a name and its control on
  one line, no card around it, the explanation in the name's tooltip. Used by both Settings windows and
  a model's Parameters.
- `Palette`: the Ctrl+K search, one per app.
- `HubAvatar`, `Facts`, `Menu`, `Split`, `PageTop`, `PageTabs`: the rest of a page.

**Icons:** `lucide-svelte`, sized to the text beside them. The brand mark is the rope Q
(`src/assets/mark.png`); `LedMark` is the same Q in lit dots.

## The LEDs

One host (`lib/ledCanvas.ts`), only lit dots, **never a dark plate behind them**.

| Component | Says |
|---|---|
| `FireField` / `BusyStrip` / `CardStage` | a model working, and when it worked |
| `LedScene` | the chat is thinking: seven little films, 22x14 dots, a new one every 3 s |
| `PaintingFire` | a picture being made; the height of the fire is what is left to do |
| `LedChase` | a small wait inside a row, and the answer still being written |
| `LedMark` | the Q on an empty chat or a page with nothing running: one run of light on appearing, then one every 30 s |
| the audio player's waveform | how far a recording has played |

`LiveLine` is the one way to say "wait": a scene and what is being waited for, in words. The fire is
for models and pictures; it is not a thinking animation.

## Motion

Colour changes 120-200ms, nothing bouncy outside the LEDs. Every animation honours
`prefers-reduced-motion` (the LED host drops to 6 Hz and tells the drawing to hold still).

## Accessibility and platform

- Visible `:focus-visible` ring on every control, hidden for pointer users. Text contrast 4.5:1.
- `text-micro` (12px) is the minimum size.
- Interface scale is CSS `zoom` on `:root`. Viewport units are always divided by `--qm-scale`, and
  anything positioned from a `getBoundingClientRect()` goes through `lib/uiZoom.ts`.
- No `-webkit-font-smoothing` override (it thins every glyph on macOS).

## Writing (UI copy and docs)

- No em dashes. Use a colon, comma or parentheses.
- Labels are nouns, buttons are verbs, both in sentence case.
- "picture" and "recording", not "output"; "unload", not "evict"; "main memory", not "host RAM".
- `-` for "no data yet", never an empty cell.

## Anti-patterns (reject these)

- A coloured edge on a chosen row, uppercase kicker labels, a chip around plain metadata.
- Cards in cards, resting shadows, gradients, glass, a plate behind LEDs.
- A status dot beside every row. One live thing lights up; the rest is quiet.
- A slider whose knob is a blank circle, or a memory number without `GB`.
- Palette colours instead of tokens; orange for categories or decoration.
- A custom class named after a Tailwind utility (`collapse`, `hidden`, `grid`, ...).
- A new dropdown, button or toggle style when a shared one exists.

## Known debt

- The playground below 768px keeps its older arrangement; its layout was not part of the redesign.
- `.chat-prose code` names its own mono stack instead of `--font-mono`.
- Settings keeps its technical wording (Target VRAM, OOM guard).
