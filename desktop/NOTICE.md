# TokenSaver Desktop

The Linux, Windows and macOS Desktop bundles combine the CLI and window in one executable.
See LICENSE and THIRD_PARTY_NOTICES.md for the core distribution.

The desktop window uses Wails with the system webview. THIRD_PARTY.txt
contains license texts for the Go modules used by the desktop window and the
Space Grotesk and JetBrains Mono fonts. The fonts ship unmodified. All artwork,
styles and scripts load from the executable.

The guided tour uses [Driver.js 1.14.0](https://www.npmjs.com/package/driver.js/v/1.14.0).
Its MIT license is included in THIRD_PARTY.txt. The build verifies and embeds
the published browser assets. The tour works offline.

The activity charts use [Chart.js 4.6.4](https://www.npmjs.com/package/chart.js/v/4.6.4)
including @kurkle/color 0.6.6. Both MIT licenses are in THIRD_PARTY.txt.
The verified bundle runs locally without a CDN.

## Agent icons

These product marks identify their respective clients. They belong to their owners and imply no endorsement. SVGs contain only static vector markup (no scripts or external references).

| File | Source |
| --- | --- |
| `ui/brands/minimax-code.svg` | Original TokenSaver monogram for MiniMax Code, not an official product mark |
| `ui/brands/gemini.png` | Gemini CLI product icon, `https://geminicli.com/icon.png` |
| `ui/brands/cursor.svg` | Cursor product favicon, `https://cursor.com/favicon.svg` |
| `ui/brands/copilot.svg` | [GitHub Copilot, Octicons](https://github.com/primer/octicons/blob/main/icons/copilot-24.svg) |
| `ui/brands/cline.svg` | Cline official icon asset, `https://cline.bot/assets/branding/logos/cline-icon-dark.svg` |
| `ui/brands/windsurf.svg` | Windsurf product favicon, `https://windsurf.com/favicon.svg` |
| `ui/brands/antigravity.png` | Google Antigravity product icon, `https://antigravity.google/assets/image/antigravity-logo.png` |
| `ui/brands/codex.png` | [OpenAI Codex extension](https://marketplace.visualstudio.com/items?itemName=openai.chatgpt) |
| `ui/brands/claude.png` | [Anthropic Claude Code extension](https://marketplace.visualstudio.com/items?itemName=anthropic.claude-code) |
| `ui/brands/claude-desktop.png` | Claude Desktop application icon from the installed Linux package |
| `ui/brands/zcode.png` | ZCode application icon from the installed Linux package |
| `ui/brands/opencode.svg`, `ui/brands/opencode-dark.svg` | [OpenCode brand assets](https://opencode.ai/brand) |
| `ui/brands/vibe.svg` | [Mistral](https://mistral.ai/favicon.svg) |
| `ui/brands/kiro.ico` | [Kiro](https://kiro.dev/favicon.ico) |
| `ui/brands/jetbrains.png` | [JetBrains](https://www.jetbrains.com/apple-touch-icon.png) |
| `ui/brands/vscode.png` | [Visual Studio Code](https://code.visualstudio.com/assets/apple-touch-icon.png) |
| `ui/brands/devin.svg` | Devin product favicon, `https://devin.ai/favicon.svg` |
| `ui/brands/zed.svg` | Zed official brand page logomark, `https://zed.dev/brand` (flat black variant) |
| `ui/brands/qwen-code.svg` | Qwen Code desktop logo in its official repository, `https://github.com/QwenLM/qwen-code/blob/main/packages/desktop/bootstrap/qwen-code-logo.svg` |

## Linux AppImage runtime

Only the AppImage includes the prebuilt [Type 2 runtime](https://github.com/AppImage/type2-runtime/tree/fedfad51acc2860b2916a1eef32ba4a500ff31ef).
Its [license and dependency list](https://github.com/AppImage/type2-runtime/blob/fedfad51acc2860b2916a1eef32ba4a500ff31ef/LICENSE)
identify the statically linked libraries and their respective terms.
The runtime also lists these in its help output.

- [musl libc](https://git.musl-libc.org/cgit/musl/tree/COPYRIGHT)
- [libfuse](https://github.com/libfuse/libfuse/blob/master/LGPL2.txt)
- [squashfuse](https://github.com/vasi/squashfuse/blob/master/LICENSE)
- [libzstd](https://github.com/facebook/zstd/blob/dev/LICENSE)
- [zlib](https://zlib.net/zlib_license.html)

## MIT license for GitHub Octicons and the AppImage runtime

GitHub Octicons — Copyright (c) 2026 GitHub Inc.

AppImage Type 2 runtime — Copyright (c) 2004-23 probonopd

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
