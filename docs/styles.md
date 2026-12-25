# Adding a page style (a theme pack)

A style changes how the console is laid out (cards, tables, spacing,
type, and whether the navigation is a sidebar or a top bar). Colour
comes from the default Matcha palette, the Country palette or one of
nineteen colour themes (Classic Indigo to Obsidian, each light and
dark; the first three are free, the other sixteen registered);
the palette button beside the name cycles light Matcha, Country and dark Matcha (a
colour theme toggles light/dark). A style
must work in every theme, so it uses the theme's colour variables
rather than fixed colours.

A style is a **theme pack**: one folder, `web/ui/styles/<id>/`, that holds
everything the style is. Nothing else in the program names it: adding or
removing a style touches that folder only. The id is lowercase letters,
digits and `-`.

```
web/ui/styles/<id>/
  theme.json   what the style is (below)
  style.css    its rules
```

1. Write `style.css`. Scope every rule under `:root[data-style="<id>"]` and
   use the theme's colour variables (`--panel`, `--border`, `--text`,
   `--accent`, the status colours …) rather than fixed colours.
2. Write `theme.json`:

   ```json
   {
     "id": "noc",
     "registered": true,
     "order": 10,
     "chrome": "top",
     "names": { "en": "Modern Dashboard", "zh": "现代仪表盘" }
   }
   ```

   - `id` is the folder's name.
   - `registered`: a style is free unless this is true. A registered style
     is listed for everyone and can be previewed anywhere (its files are
     served to all, and the console shows it in the current tab only), but
     it can be kept — as the default, for an account, on the status pages —
     only on a registered installation.
   - `order` places it in the lists (lower first, then by id).
   - `chrome` is where the menu goes: `side` (the default) or `top`.
   - `names` is its name by language code (the codes of
     `internal/i18n/locales`). English is required; a language without a
     name shows the English one. The locale files are not touched.
3. Check it: the default palette and every colour theme, light and dark,
   a phone width, right-to-left (Arabic, Urdu),
   and colour contrast (WCAG AA) on the console and the public status
   page. `go test ./web` checks the pack's files, the names and that every
   rule is scoped; `node e2e/themes.cjs bin/unagikuma` opens ten pages in
   every style and colour theme and measures the contrast of every text.

"classic" is the base stylesheet itself and has no file of its own.
Its section "Look" sets surfaces, marks and shapes on top of the layout
rules. Status has two families of colour: `--ok`, `--critical` and the
like are for text and hold AA; `--ok-mark`, `--critical-mark` and the like
are brighter and only fill a shape (a bar, a dot, a hexagon). In the
default light palette the menu is dark; under a colour theme the page has
`data-skin` and the menu wears the theme's own `--side` colours.
The shipped styles are Classic (sidebar) and the three registered
styles: retail (Chain Store, tiles at the side), noc (Modern Dashboard,
top menu) and atelier (Craftsman Workshop, index tabs down the right
edge). All four styles wear the same colour
themes: the base palettes and three themes are free, and the other
sixteen colour themes are kept only on a registered installation
(previewed in the tab otherwise), like the three registered styles. A stored choice naming
any other style falls back to "classic".

## Right-to-left languages

The page's `dir` attribute is `rtl` for Arabic and Urdu. Write sizes and
positions with logical properties (`padding-inline-start`,
`inset-inline-end`, `border-start-start-radius`) so they follow it. A
decoration that has no logical form (a shadow with a sideways offset, a
gradient that runs to the right, an edge bar drawn with a left border or a
clip-path) needs a mirrored rule under `:root[dir="rtl"][data-style="<id>"]`:
`go test ./web` fails a style that has one without the other.
