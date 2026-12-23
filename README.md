## ekesti.dev/etch-editor

A full-featured, strictly layered, **headless/styleless-first** code editor and diff viewer for [Etch](https://ekesti.dev/etch), designed to meet IDE and code-review requirements (such as `See`) with clean separation between core text/diff logic and GPU UI rendering.

### Architecture (Strict Bottom-Up Import DAG)

Unlike monolithic single-package editor toolkits, `etch-editor` enforces a strict 5-layer DAG via `TestLayerImportDAG` in [imports_test.go](imports_test.go) — every headless layer (`buffer`, `syntax`, `model`, `diff`) has zero UI/Etch imports and can be tested, embedded in CLI/LSP workers, or paired with custom frontends independently:

| Layer | Package | Imports | Responsibilities |
| :--- | :--- | :--- | :--- |
| **L0** | `buffer` | stdlib only | Persistent CoW B-Tree rope, lock-free `O(1)` immutable `Snapshot`s, `O(log N)` byte/rune/UTF-16/line coords, mixed `LF`/`CRLF`/`CR` preservation, coalescing & named Undo/Redo, undo-to-saved dirty tracking (`IsDirty`/`Modified`), `EditRemote` undo rebasing, `ChangesSince`, `DetectIndent`. |
| **L1** | `syntax` | `buffer`, `ekesti.dev/limn` | Powered by [ekesti/limn](https://github.com/ekesti/limn) (184 built-in languages with embedded sub-languages, offline `DetectIn`), dual-budget `LimnHighlighter` (exact `limn.Checkpoint` early-convergence + bounded sliding-window LRU for multi-MB files), `HighlighterFunc`, LSP `SemanticToken` + `MergeTokens` overlay, `MatchBracket`, `IndentFolder`, `BraceFolder`, `BraceIndenter`, and `SyntaxSelector`/`BracketSelector`. |
| **L2** | `model` | `buffer`, `syntax`, `ekesti.dev/limn` | Headless `State` (shared-buffer multi-view sync), multi-cursor selections & editing commands, `CursorShape` (`Bar`/`Block`/`Underline`) + `NoInputMethod` for Vim modal engines, `WhitespaceMode` (`Selection`/`Trailing`/`All`), `WrapGuides`, `SetSemanticTokens`, `CmdSelectLarger`/`CmdSelectSmaller` stack, `CommandNamed` registry, `InputEvent` + `OnInput` hook, `DisplayMap` (cached sorted folds, soft wrap, inlays, replacements, inter-line blocks, sticky headers), `FindState`, `SnippetSession`, semantic annotations, `CompletionState`, `HoverState`, `GoToLineState`. |
| **L2** | `diff` | `buffer`, `syntax`, `model` | Myers `O(ND)` line diff (`IgnoreWhitespace`), `InlineMode` (`Word`/`Char`/`None`), `ParseUnifiedDiff`, `FormatUnifiedDiff` & `FormatSingleHunkPatch` (`git apply` compatible), `GutterDiff` (git gutter bars/wedges), headless `DiffState` (split & unified alignment, collapsible context separators, live re-diff, hunk Revert/Accept, `LineRange` selection, `Flag`s, `ScrollMarks`, inter-line `ReviewBlock`s). |
| **L3** | `view` | `buffer`, `syntax`, `model`, `diff`, `ekesti.dev/limn/*`, public `ekesti.dev/etch/*` | GPU-canvas `Editor` & `DiffView`, `EditorController` & `DiffController`, `ThemeFromLimn` (all 25 Limn themes + zero-map-lookup `[limn.KindCount]ui.Color` palette), bounded 512-entry per-line `gfx/text` shaping LRU, L1 `ScrollState`, L1 `CurveStep` caret blink & `ui.Spring` caret glide (0 L2 parent rebuilds), UTF-16 `TextInputClient` IME, virtual `AccessProvider` line boxes, shift-accurate inline `Replacement`s & mounted `Block`s, minimap, sticky headers, overview scroll marks, multi-line diff gutter range selection, and headless `*Parts` callbacks. |

### Performance & Etch Best Practices

- **Zero L2 parent rebuilds on scroll, caret blink, or caret glide:** `Editor` and `DiffView` drive scrolling via L1 `ui.ScrollState` + `Canvas.Draw` (`Ref.RequestDraw`), caret blink via L1 `ui.Tween(CurveStep)`, and optional caret glide via L1 `ui.Spring`.
- **O(visible lines) rendering & O(log F) fold chevrons:** Only visible viewport rows are tokenized, shaped, and painted (`Canvas.DrawTextColored`), keeping 100,000-line scroll frames under `0.4 ms/op`.
- **Pure Go (`CGO_ENABLED=0`) & zero internal imports:** Verified across macOS, Linux, and Windows builds, with `-race` and `uitest.AssertNoDevWarnings` gates.

### Verification

```bash
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```

### Examples

- `go run ./examples/code-editor`
- `go run ./examples/diff-viewer`
