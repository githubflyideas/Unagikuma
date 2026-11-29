# Adding a page style (a theme pack)

A style changes how the console is laid out (cards, tables, spacing,
type, and whether the navigation is a sidebar, a top bar or a bottom
bar). Colour comes from five shared palettes (Calm, Perfume, Country, Industrial, Passion); click the logo to cycle them.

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
     is listed for everyone and can be picked or set as the default
     anywhere, but its files are served only on a registered installation
     or while the installation's seven-day style trial (from the first
     time a registered style is switched on) is running.
   - `order` places it in the lists (lower first, then by id).
   - `chrome` is where the menu goes: `side` (the default), `top` or `bottom`.
   - `names` is its name by language code (the codes of
     `internal/i18n/locales`). English is required; a language without a
     name shows the English one. The locale files are not touched.
3. Check it: every palette, a phone width, right-to-left (Arabic, Urdu),
   and colour contrast (WCAG AA) on the console and the public status
   page. `go test ./web` checks the pack's files, the names and that every
   rule is scoped.

"classic" is the base stylesheet itself and has no file of its own.
The shipped styles are Classic (sidebar) and the four registered
scenario styles: retail (Chain Store, tiles at the side), noc (Modern
Dashboard, top menu), starbridge (Starship, bottom menu) and atelier
(Craftsman Workshop, index tabs at the side). All five styles use the same
five palettes. A stored choice naming any other style falls back to
"classic".
