# Third-Party Notices

This project incorporates or adapts permissively licensed (MIT) open-source game data, OCR models, and ecosystem tooling conventions from the following third-party projects. Each project's original copyright and MIT permission notice is preserved below.

No code, data, or assets from AGPL, GPL, custom-licensed, or unlicensed repositories are included in this repository.

---

## 1. `Gloaming02/silverpalace-auto`

- **Source**: <https://github.com/Gloaming02/silverpalace-auto>
- **Commit**: [`4adeadae3c4447825361ec185c0d352c5e1f01ca`](https://github.com/Gloaming02/silverpalace-auto/commit/4adeadae3c4447825361ec185c0d352c5e1f01ca)
- **License**: MIT License (`Copyright (c) 2026 Gloaming02`)
- **Imported / Adapted Paths**:
  - `data/scarlet_gambit/{hand_types,drinks,insignias,wax_seals}.json` & `data/scarlet_gambit/informants/*.json` — Simplified Chinese (`zh_cn`) Scarlet Gambit catalog entries, descriptions, OCR disambiguation aliases, Drink per-level upgrade deltas, and scoring rule cross-verification (adapted from upstream `ref_desc.json`, `cards.json`, `score.py`, `market.py`, `advise.py`, and `name_check.py`).
  - `data/coffeehouse/ui_layout.json`, `internal/domain/coffeehouse/` & `docs/domains/minigames/coffeehouse/rules.md` — Coffeehouse (`咖啡工坊`) 720p-scaled in-match 2-step ingredient grid geometry, self-template order-to-tile matching concept, Heat/Foam QTE tracking formulas, and red-cost/refill safety guardrails (adapted from upstream `coffee/coffee.py` and `coffee/使用说明.txt`).

```text
MIT License

Copyright (c) 2026 Gloaming02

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

---

## 2. `MaaXYZ/MaaCommonAssets`

- **Source**: <https://github.com/MaaXYZ/MaaCommonAssets>
- **Commit**: [`dabcd4681ac990dc4361de26416d986abd80e4aa`](https://github.com/MaaXYZ/MaaCommonAssets/commit/dabcd4681ac990dc4361de26416d986abd80e4aa)
- **License**: MIT License (`Copyright (c) 2023 MAA`)
- **Imported Paths**:
  - `assets/resource/base/model/ocr/det.onnx` (from `OCR/ppocr_v6/small/det.onnx`)
  - `assets/resource/base/model/ocr/rec.onnx` (from `OCR/ppocr_v6/small/rec.onnx`)
  - `assets/resource/base/model/ocr/keys.txt` (from `OCR/ppocr_v6/small/keys.txt`)

```text
MIT License

Copyright (c) 2023 MAA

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

---

## 3. `YXHXianYu/MaaSP`

- **Source**: <https://github.com/YXHXianYu/MaaSP> (authored by `YXHXianYu`, v0.3.1)
- **Commit**: [`3ea2cb51695701c1238bc118f646f7ab821015e4`](https://github.com/YXHXianYu/MaaSP/commit/3ea2cb51695701c1238bc118f646f7ab821015e4)
- **License**: MIT License (`Copyright (c) 2024 MaaXYZ` in upstream `LICENSE`)
- **Imported / Adapted Paths**:
  - `assets/resource/base/pipeline/{lifecycle,navigation}/` & `assets/resource/base/pipeline/domains/dailies/{estate,events,mail,pass_entry,pass_scopes,todo}.json` & `assets/resource/base/pipeline/domains/combat/arena_entry.json` (adapted from upstream `assets/resource/pipeline/{common,estate,events,mail,pass,stamina,todo}.json`, converted to MaaFramework 6.0 Pipeline v2 schema)
  - `assets/resource/base/image/stamina/difficulty_lock.png` (from `assets/resource/image/stamina/difficulty_lock.png`)
  - `assets/resource/base/image/stamina/reward_book_marker.png` (from `assets/resource/image/stamina/reward_book_marker.png`)
  - Also aligned with upstream Project Interface v2 ecosystem layout conventions, controller profile naming (`Win32-Front`, `Win32-Background`, `720p` short-side scale), and non-colliding `SP_*` / `SG_*` namespaces.

```text
MIT License

Copyright (c) 2024 MaaXYZ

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

---

## 4. `KhazixW2/Everything-Maa`

- **Source**: <https://github.com/KhazixW2/Everything-Maa>
- **Commit**: [`ad590506eb9a21e78b709418bedafc4ac0068d38`](https://github.com/KhazixW2/Everything-Maa/commit/ad590506eb9a21e78b709418bedafc4ac0068d38) (npm 0.2.1)
- **License**: MIT
- **Imported paths**: `.agents/skills/maa-*/`

```text
MIT License

Copyright (c) 2026 Everything Maa contributors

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
