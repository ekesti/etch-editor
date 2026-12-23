# ekesti.dev/etch-editor

A full-featured, strictly layered, **headless/styleless-first** code editor and diff viewer for [Etch](https://ekesti.dev/etch).

## Architecture (Strict Bottom-Up Import DAG)

Enforced continuously by `TestLayerImportDAG` in [imports_test.go](imports_test.go):

| Layer | Package | Imports | Responsibilities |
| :--- | :--- | :--- | :--- |
| **L0** | `buffer` | stdlib only | Persistent CoW B-Tree rope, lock-free `O(1)` immutable `Snapshot`s, `O(log N)` byte/rune/UTF-16/line coords, mixed `LF`/`CRLF`/`CR` preservation, coalescing/named Undo/Redo, `EditRemote` undo rebasing, `ChangesSince`, `DetectIndent`. |
| **L1** | `syntax` | `buffer` | Pluggable `Language`, `Tokenizer`, incremental `LineHighlighter` (early state convergence), `MatchBracket`, `IndentFolder`, `BraceFolder`, `BraceIndenter`, built-in Go/JS/TS/Python/JSON/Markdown/Plain languages. |
| **L2** | `model` | `buffer`, `syntax` | Headless `State` (shared-buffer multi-view sync), multi-cursor selections & editing commands, `InputEvent` + `OnInput` modal Vim hook, `Keymap`, `DisplayMap` (folds, soft wrap, inlays, replacements, inter-line blocks, sticky headers), `FindState`, `SnippetSession`, semantic styleless annotations, `CompletionState`, `HoverState`, `GoToLineState`. |
| **L2** | `diff` | `buffer`, `syntax`, `model` | Pure Myers `O(ND)` line diff (`IgnoreWhitespace`), word-level `DiffWords`, unified `ParseUnifiedDiff`, `GutterDiff` (git gutter marks), headless `DiffState` (split & unified alignment, collapsible context separators, live re-diff, hunk Revert/Accept, inter-line review blocks). |
| **L3** | `view` | `buffer`, `syntax`, `model`, `diff`, public `ekesti.dev/etch/*` | GPU-canvas `Editor` & `DiffView` with bounded per-line `gfx/text` shaping LRU, L1 `ScrollState`, L1 `CurveStep` caret blink & `ui.Spring` caret glide (0 L2 parent rebuilds), UTF-16 `TextInputClient` IME, virtual `AccessProvider` line boxes, mounted interactive `Block`/`Replacement` widgets, minimap, sticky headers, and headless `*Parts` render callbacks. |

## Performance & Etch Best Practices

- **Zero L2 parent rebuilds on scroll, caret blink, or caret glide:** `Editor` and `DiffView` drive scrolling through L1 `ui.ScrollState` + `Canvas.Draw` (`Ref.RequestDraw`), caret blink through L1 `ui.Tween(CurveStep)`, and optional caret glide through L1 `ui.Spring`.
- **O(visible lines) shaping & rendering:** Only rows intersecting the active viewport are tokenized, shaped (via a bounded 512-entry LRU cache), and painted via `Canvas.DrawTextColored`.
- **Pure Go (`CGO_ENABLED=0`) & zero internal imports:** Verified across macOS, Linux, and Windows builds, with `-race` and `uitest.AssertNoDevWarnings` gates.

## Verification

```bash
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```

## Examples

- `go run ./examples/code-editor`
- `go run ./examples/diff-viewer`
