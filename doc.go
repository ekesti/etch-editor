// Package etcheditor is the root module documentation package for
// ekesti.dev/etch-editor, a strictly layered, headless-first code editor and
// diff viewer built for Etch.
//
// Packages:
//   - buffer: persistent copy-on-write rope buffer, immutable snapshots, UTF-16/line coords, undo/redo.
//   - syntax: pluggable highlighter, bracket matching, folding, indentation, and structural selection contracts.
//   - model: headless editor engine (multi-cursor, DisplayMap, commands, find/replace, snippets, LSP controllers).
//   - diff: pure line/word diff engine, patch parser, and editable split/unified DiffState.
//   - view: headless Etch UI adapter (viewport-only Canvas renderer, L1 scroll/caret, IME, a11y, *Parts slots).
package etcheditor
