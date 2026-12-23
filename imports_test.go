package etcheditor_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulePrefix = "ekesti.dev/etch-editor/"

// TestLayerImportDAG enforces the strict bottom-up tier boundaries of etch-editor:
//   - buffer: stdlib only
//   - syntax: buffer + ekesti.dev/limn only
//   - model: buffer, syntax (+ ekesti.dev/limn) only
//   - diff: buffer, syntax, model (+ ekesti.dev/limn) only
//   - view: buffer, syntax, model, diff + ekesti.dev/limn/* + public ekesti.dev/etch/* (never etch/internal/*)
//   - examples/*: never imports ekesti.dev/etch/internal/*
func TestLayerImportDAG(t *testing.T) {
	t.Parallel()

	allowed := map[string][]string{
		"buffer": {},
		"syntax": {"buffer"},
		"model":  {"buffer", "syntax"},
		"diff":   {"buffer", "syntax", "model"},
		"view":   {"buffer", "syntax", "model", "diff"},
	}
	allowEtch := map[string]bool{
		"view":     true,
		"examples": true,
	}
	allowLimn := map[string]bool{
		"syntax":   true,
		"model":    true,
		"diff":     true,
		"view":     true,
		"examples": true,
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(path), "/")
		if len(parts) < 2 {
			return nil
		}
		layer := parts[0]
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(impPath, "ekesti.dev/etch/internal/") {
				t.Errorf("%s imports forbidden Etch internal package %q", path, impPath)
			}
			if strings.HasPrefix(impPath, "ekesti.dev/etch") && !allowEtch[layer] {
				t.Errorf("%s (layer %q) must not import Etch package %q", path, layer, impPath)
			}
			if (impPath == "ekesti.dev/limn" || strings.HasPrefix(impPath, "ekesti.dev/limn/")) && !allowLimn[layer] {
				t.Errorf("%s (layer %q) must not import limn package %q", path, layer, impPath)
			}
			if strings.HasPrefix(impPath, modulePrefix) {
				target := strings.Split(strings.TrimPrefix(impPath, modulePrefix), "/")[0]
				if target == layer {
					continue
				}
				if rules, ok := allowed[layer]; ok && !slices.Contains(rules, target) {
					t.Errorf("%s (layer %q) imports disallowed sibling/higher layer %q (%q)", path, layer, target, impPath)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
}
