## ekesti.dev/etch-editor

A headless-first code editor and diff viewer for [Etch](https://ekesti.dev/etch), powered by [Limn](https://github.com/ekesti/limn) for syntax highlighting.

### Packages

- `buffer` — Persistent copy-on-write rope buffer with immutable snapshots, UTF-16 coordinates, line-ending preservation, and undo/redo.
- `syntax` — Incremental syntax highlighting via `ekesti.dev/limn` (184 languages), LSP semantic-token overlay merging, bracket matching, folding, indentation, and structural selection.
- `model` — Headless editor state with multi-cursor editing, keymaps, modal input hooks, soft wrap, folds, inlays, replacements, inter-line blocks, find/replace, snippets, diagnostics, and LSP completion/hover state.
- `diff` — Myers line and word/character diffing, unified patch parsing and formatting, git gutter markers, and headless split/unified diff state.
- `view` — GPU-accelerated Etch `Editor` and `DiffView` components with IME, accessibility, minimap, sticky headers, Limn theme support (`ThemeFromLimn`), and customizable overlay parts.

### Install

```bash
go get ekesti.dev/etch-editor
```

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
