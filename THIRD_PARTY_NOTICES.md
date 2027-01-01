# Embedded parsers

The following parsers are bundled through [gotreesitter v0.59.0](https://github.com/odvcencio/gotreesitter/tree/v0.59.0). The MIT license below applies to the runtime and these grammar tables.

- [bash](https://github.com/tree-sitter/tree-sitter-bash/blob/a06c2e4415e9bc0346c6b86d401879ffb44058f7/LICENSE) Copyright (c) 2017 Max Brunsfeld
- [blade](https://github.com/EmranMR/tree-sitter-blade/blob/b5291d1ba207a8ebb8383b2ecb8a8a6535210a50/LICENSE) Copyright (c) 2023 Emran Mashhadi Ramezan
- [c](https://github.com/tree-sitter/tree-sitter-c/blob/b780e47fc780ddc8da13afa35a3f4ed5c157823d/LICENSE) Copyright (c) 2014 Max Brunsfeld
- [c_sharp](https://github.com/tree-sitter/tree-sitter-c-sharp/blob/9150f7d56bb47f1a809fa23623f1ba1413e93fa9/LICENSE) Copyright (c) 2014-2023 Max Brunsfeld, Damien Guard, Amaan Qureshi, and contributors.
- [cpp](https://github.com/tree-sitter/tree-sitter-cpp/blob/c009222808634c1014f82438d4883753516a2c24/LICENSE) Copyright (c) 2014 Max Brunsfeld
- [dart](https://github.com/UserNobody14/tree-sitter-dart/blob/be07cf7118d3dba06236a3f19541685a68209934/LICENSE) Copyright (c) 2020-2023 UserNobody14 and others
- [java](https://github.com/tree-sitter/tree-sitter-java/blob/e10607b45ff745f5f876bfa3e94fbcc6b44bdc11/LICENSE) Copyright (c) 2017 Ayman Nadeem
- [javascript](https://github.com/tree-sitter/tree-sitter-javascript/blob/58404d8cf191d69f2674a8fd507bd5776f46cb11/LICENSE) Copyright (c) 2014 Max Brunsfeld
- [kotlin](https://github.com/fwcd/tree-sitter-kotlin/blob/1852ea17b7f60fb3f9d84e0b1555d56b46b39fb1/LICENSE) Copyright (c) 2019 fwcd
- [lua](https://github.com/tree-sitter-grammars/tree-sitter-lua/blob/10fe0054734eec83049514ea2e718b2a56acd0c9/LICENSE.md) Copyright (c) 2021 Munif Tanjim
- [php](https://github.com/tree-sitter/tree-sitter-php/blob/3fda2fb9577166c6399834917f9844f30370beea/LICENSE) Copyright (c) 2017 Josh Vera, GitHub Copyright (c) 2019 Max Brunsfeld, Amaan Qureshi, Christian Frøystad, Caleb White
- [python](https://github.com/tree-sitter/tree-sitter-python/blob/26855eabccb19c6abf499fbc5b8dc7cc9ab8bc64/LICENSE) Copyright (c) 2016 Max Brunsfeld
- [ruby](https://github.com/tree-sitter/tree-sitter-ruby/blob/ad907a69da0c8a4f7a943a7fe012712208da6dee/LICENSE) Copyright (c) 2016 Rob Rix
- [rust](https://github.com/tree-sitter/tree-sitter-rust/blob/77a3747266f4d621d0757825e6b11edcbf991ca5/LICENSE) Copyright (c) 2017 Maxim Sokolov
- [swift](https://github.com/alex-pinkus/tree-sitter-swift/blob/171fa3bc343233fe07f5e17205aaada33d778825/LICENSE) Copyright (c) 2021 alex-pinkus
- [tsx](https://github.com/tree-sitter/tree-sitter-typescript/blob/75b3874edb2dc714fb1fd77a32013d0f8699989f/LICENSE) Copyright (c) 2017 Max Brunsfeld
- [typescript](https://github.com/tree-sitter/tree-sitter-typescript/blob/75b3874edb2dc714fb1fd77a32013d0f8699989f/LICENSE) Copyright (c) 2017 Max Brunsfeld
- [vue](https://github.com/tree-sitter-grammars/tree-sitter-vue/blob/ce8011a414fdf8091f4e4071752efc376f4afb08/LICENSE) Copyright (c) 2024 Amaan Qureshi <amaanq12@gmail.com>

```text
MIT License

Copyright (c) 2026 Oscar Villavicencio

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
```

## Linux and Windows tray

- [fyne.io/systray v1.12.3-0.20261206225023-c258127a252a](https://github.com/fyne-io/systray) — [Apache 2.0 license](licenses/fyne-systray.txt)
- [github.com/godbus/dbus/v5 v5.2.4](https://github.com/godbus/dbus) — [BSD license](licenses/godbus.txt)

## Command rewriting, filter files and settings lookups

- [go.yaml.in/yaml/v3 v3.0.6](https://go.yaml.in/yaml/v3) — YAML parsing. [MIT and Apache notices](licenses/go-yaml.txt) and [Apache 2.0 terms](licenses/mcp-go-sdk.txt).

- [mvdan.cc/sh/v3 v3.15.0](https://github.com/mvdan/sh) — command parsing and
  printing in the hook rewriter. BSD 3-Clause, Copyright (c) 2016 Daniel Martí.

```text
Copyright (c) 2016 Daniel Martí. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

  1. Redistributions of source code must retain the above copyright notice,
     this list of conditions and the following disclaimer.

  2. Redistributions in binary form must reproduce the above copyright notice,
     this list of conditions and the following disclaimer in the documentation
     and/or other materials provided with the distribution.

  3. Neither the name of the copyright holder nor the names of its
     contributors may be used to endorse or promote products derived from this
     software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

- [github.com/pelletier/go-toml/v2 v2.4.3](https://github.com/pelletier/go-toml) —
  TOML filter files and source lookups. MIT, Copyright (c) Thomas Pelletier.

```text
MIT License

Copyright (c) Thomas Pelletier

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
```

## Additional modules linked into the CLI

These license files come from the pinned Go modules. The MCP SDK license
file includes its transition notice. The [Go runtime and standard library](https://go.dev/LICENSE) and the four
Go extension modules share the [Go Authors’ license](licenses/go-x.txt).

| Module | Version | Terms |
| --- | --- | --- |
| `github.com/google/jsonschema-go` | `v0.4.3` | [License](licenses/jsonschema-go.txt) |
| `github.com/modelcontextprotocol/go-sdk` | `v1.9.1` | [License](licenses/mcp-go-sdk.txt) |
| `github.com/segmentio/asm` | `v1.1.3` | [License](licenses/segmentio-asm.txt) |
| `github.com/segmentio/encoding` | `v0.5.4` | [License](licenses/segmentio-encoding.txt) |
| `github.com/yosida95/uritemplate/v3` | `v3.0.2` | [License](licenses/uritemplate.txt) |
| `golang.org/x/oauth2` | `v0.35.0` | [License](licenses/go-x.txt) |
| `golang.org/x/sync` | `v0.25.0` | [License](licenses/go-x.txt) |
| `golang.org/x/sys` | `v0.50.0` | [License](licenses/go-x.txt) |
| `golang.org/x/time` | `v0.15.0` | [License](licenses/go-x.txt) |

Desktop distributions also include [the desktop notice](desktop/NOTICE.md)
and [licenses for desktop dependencies and fonts](desktop/THIRD_PARTY.txt).

## Project history

[RTK](https://github.com/rtk-ai/rtk) inspired command-output filtering.
Earlier revisions included 16 adapted TOML filters. They have been replaced
with independently authored rules and examples. If distributing an earlier
revision, consult its own notices and the original files for attribution.
