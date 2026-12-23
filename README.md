# etch-editor (`ekesti.dev/etch-editor`)

A headless, styleless-first code editor and diff viewer for [Etch](https://ekesti.dev/etch), written in pure Go (`CGO_ENABLED=0`).

## Layered Architecture

Every layer below `view` has **zero UI/GPU dependencies** and is enforced by `TestLayerImportDAG` in `imports_test.go`:

| Layer | Package | Responsibility | Allowed Internal Imports |
| :--- | :--- | :--- | :--- |
| **L0** | `buffer` | Persistent copy-on-write Rope, `O(1)` immutable goroutine-safe `Snapshot`, Byte/Rune/UTF-16/`Pos` coordinates, atomic `Edit` & `EditRemote`, grouped/named Undo/Redo, CRLF/LF preservation, indent detection | stdlib only |
| **L1** | `syntax` | Pluggable `Language`, `Highlighter` (line-state & incremental), `TokenKind`, `BracketMatcher`, `Folder`, `Indenter`, `SyntaxSelector`, plus reference tokenizers | `buffer` |
| **L2** | `model` | Headless editor state: `DisplayMap` (folds, soft wrap, inlays, inline replacements, inter-line blocks), multi-cursor & selections, commands & keymap, modal `OnInput` hook, Find/Replace, snippet tabstops, annotations/diagnostics/gutter marks/links, headless completion/hover/find/goto controllers | `buffer`, `syntax` |
| **L2** | `diff` | Pure Myers/Patience line diff + word-level inline diff, `IgnoreWhitespace`, unified `FilePatch` parser/applier, collapsible context alignment, editable `DiffState` | `buffer`, `syntax`, `model` |
| **L3** | `view` | Headless Etch UI adapter (`Editor` & `DiffView`): viewport-only `ui.Canvas` painter with per-line `gfx/text` LRU shaping, L1 `ScrollState` & L1 `CurveStep` caret blink/glide, mounted `Replacement`/`Block` overlays, headless `*Parts` render slots, `sys/input.TextInputClient` (UTF-16 IME), and `ui.AccessProvider` | `buffer`, `syntax`, `model`, `diff`, public `ekesti.dev/etch/*` |

## Verification

```sh
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```
