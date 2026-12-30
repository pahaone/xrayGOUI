# Twemoji Country Flags (fonts/TwemojiCountryFlags.woff2)

`TwemojiCountryFlags.woff2` renders country flag emoji (regional indicator
pairs like `🇫🇮`) as real flags. Windows' `Segoe UI Emoji` (and therefore all
Chromium-based browsers on Windows) shows such pairs as two letters instead.

- File taken from npm package `country-flag-emoji-polyfill@0.1.10`
  (`dist/TwemojiCountryFlags.woff2`), MIT licensed:
  <https://github.com/talkjs/country-flag-emoji-polyfill>
- The font is a `pyftsubset` subset of "Twemoji Mozilla"
  (<https://github.com/mozilla/twemoji-colr>) containing only the country flag
  emoji; the graphics come from Twemoji
  (<https://github.com/twitter/twemoji>), licensed under CC-BY 4.0:
  <https://creativecommons.org/licenses/by/4.0/>

The font is wired in `web/style.css` via `@font-face` with
`unicode-range: U+1F1E6-1F1FF`, so the browser only loads it for regional
indicator characters and uses the regular UI font for everything else.
