# tokensaver brand guide

![The tokensaver mark and wordmark with the type and color palette](../assets/brand.png)

Two lines of output curve around a single spark. The long point reaches back
between the lines so the mark still reads as one shape at small sizes.

## Assets

| Use | File |
| --- | --- |
| App icon, editable vector | [icon.svg](../assets/icon.svg) |
| README or high-resolution export | [1024 × 1024 PNG](../assets/icon.png) |
| Full logo on a light background | [logo.svg](../assets/logo.svg) |
| Full logo on a dark background | [logo-dark.svg](../assets/logo-dark.svg) |
| Linux and Windows tray | [48 × 48 PNG](../internal/tray/tray.png) |
| Identity preview | [brand.png](../assets/brand.png) |

Keep the icon square and the wordmark lowercase. Use the icon alone below
160 px of available width. Leave at least one quarter of the icon width
clear on each side. Keep the tray's upper right corner available for its
live session count. See the [export commands](development.md#icon-exports).

## Colors

| Name | Hex | Use |
| --- | --- | --- |
| Ink | `#191825` | Icon tile, headings and dark backgrounds |
| Signal | `#FF6740` | Spark and short accents on Ink |
| Paper | `#FFF7E9` | Output strokes, light backgrounds and text on Ink |

Use Ink on Paper or Paper on Ink for normal text. On light backgrounds,
reserve Signal for shapes and decoration. Keep fills solid.

## Typography

The wordmark uses [Space Grotesk](https://github.com/floriankarsten/space-grotesk)
SemiBold at weight 600 with kerning and −0.035 em tracking. Both SVG logos
contain outlines, so they render without a font download. For an edited logo,
set the name as one word before converting the glyphs to paths.

Use Space Grotesk 600 for headings and 400 for body text. Set command examples,
metrics and file paths in [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono)
400. Both families are available under the SIL Open Font License 1.1.
Desktop embeds both typefaces locally. Its license notices are in [THIRD_PARTY.txt](../desktop/THIRD_PARTY.txt).
