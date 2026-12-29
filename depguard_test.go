// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package collectordocumentimport

import (
	goparser "go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var gaSemverPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

func isForbiddenCoreModulePath(path string) bool {
	return path == "github.com/eshu-hq/eshu" || strings.HasPrefix(path, "github.com/eshu-hq/eshu/")
}

func isEshuModulePath(path string) bool {
	return strings.HasPrefix(path, "github.com/eshu-hq/eshu-")
}

func isForbiddenEshuVersion(modPath, version string) bool {
	if !isEshuModulePath(modPath) {
		return false
	}
	return !gaSemverPattern.MatchString(strings.TrimSpace(version))
}

func isForbiddenDatabaseDriverPath(path string) bool {
	for _, prefix := range []string{
		"github.com/jackc/pgx",
		"github.com/lib/pq",
		"github.com/mattn/go-sqlite3",
		"modernc.org/sqlite",
		"github.com/neo4j/neo4j-go-driver",
		"database/sql/driver",
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func isForbiddenTreeSitterPath(path string) bool {
	return strings.Contains(strings.ToLower(path), "tree-sitter")
}

type goModRequire struct {
	Module  string
	Version string
}

func parseGoModRequires(raw string) []goModRequire {
	var out []goModRequire
	inRequireBlock := false
	for _, line := range strings.Split(raw, "\n") {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if inRequireBlock {
			if trimmed == ")" {
				inRequireBlock = false
				continue
			}
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				out = append(out, goModRequire{Module: fields[0], Version: fields[1]})
			}
			continue
		}
		if trimmed == "require (" {
			inRequireBlock = true
			continue
		}
		if strings.HasPrefix(trimmed, "require ") {
			fields := strings.Fields(strings.TrimPrefix(trimmed, "require "))
			if len(fields) >= 2 {
				out = append(out, goModRequire{Module: fields[0], Version: fields[1]})
			}
		}
	}
	return out
}

func walkRepoGoFiles(t *testing.T, visit func(path, rel string) error) int {
	t.Helper()
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	scanned := 0
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		scanned++
		return visit(path, filepath.ToSlash(rel))
	})
	if walkErr != nil {
		t.Fatalf("walk module sources: %v", walkErr)
	}
	return scanned
}

func TestNoCoreModuleImports(t *testing.T) {
	t.Parallel()

	t.Run("seeded_boundary_classifier", func(t *testing.T) {
		t.Parallel()
		const coreRoot = "github.com/eshu-hq/eshu"
		for _, forbidden := range []string{
			coreRoot,
			coreRoot + "/go",
			coreRoot + "/go/internal/collector/document/ocr",
			coreRoot + "/go/internal/component",
			coreRoot + "/go/internal/telemetry",
		} {
			if !isForbiddenCoreModulePath(forbidden) {
				t.Errorf("isForbiddenCoreModulePath(%q) = false, want true", forbidden)
			}
		}
		for _, allowed := range []string{
			"github.com/eshu-hq/eshu-collector-document-import",
			"github.com/eshu-hq/eshu-collector-document-import/internal/ocr",
			"github.com/eshu-hq/eshu-sdk/collector",
			"github.com/eshu-hq/eshu-sdk/factschema",
			"github.com/eshu-hq/eshu-sdk/otel",
			"github.com/eshu-hq/eshu-sdk/runtimecontract/scope",
			"go.opentelemetry.io/otel",
			"go.opentelemetry.io/otel/metric",
			"go.opentelemetry.io/otel/trace",
			"github.com/go-logr/logr",
		} {
			if isForbiddenCoreModulePath(allowed) {
				t.Errorf("isForbiddenCoreModulePath(%q) = true, want false", allowed)
			}
		}
	})

	t.Run("go_sources_have_zero_core_imports", func(t *testing.T) {
		t.Parallel()
		fset := token.NewFileSet()
		var violations []string
		scanned := walkRepoGoFiles(t, func(path, rel string) error {
			file, err := goparser.ParseFile(fset, path, nil, goparser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
				if unquoteErr != nil {
					continue
				}
				if isForbiddenCoreModulePath(importPath) {
					violations = append(violations, rel+": "+importPath)
				}
			}
			return nil
		})
		if scanned < 40 {
			t.Fatalf("scanned %d .go files, want >= 40", scanned)
		}
		if len(violations) > 0 {
			sort.Strings(violations)
			t.Fatalf("forbidden github.com/eshu-hq/eshu/ imports found:\n  %s", strings.Join(violations, "\n  "))
		}
	})

	t.Run("go_mod_has_zero_core_requirements", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile("go.mod")
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "replace ") || trimmed == "replace (" {
				t.Errorf("go.mod must not contain replace directive: %q", trimmed)
			}
			for _, field := range strings.Fields(line) {
				if isForbiddenCoreModulePath(field) {
					t.Errorf("go.mod references forbidden core module path %q", field)
				}
			}
		}
	})
}

func TestGAEshuPins(t *testing.T) {
	t.Parallel()

	t.Run("seeded_ga_version_classifier", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ mod, ver string }{
			{"github.com/eshu-hq/eshu-sdk/collector", "v0.5.0-rc.1"},
			{"github.com/eshu-hq/eshu-sdk/factschema", "v0.2.0-beta.1"},
			{"github.com/eshu-hq/eshu-sdk/otel", "v0.1.0-rc.1"},
			{"github.com/eshu-hq/eshu-sdk/runtimecontract", "v0.0.0-20261226120000-abcdef123456"},
		} {
			if !isForbiddenEshuVersion(tc.mod, tc.ver) {
				t.Errorf("isForbiddenEshuVersion(%q, %q) = false, want true", tc.mod, tc.ver)
			}
		}
		for _, tc := range []struct{ mod, ver string }{
			{"github.com/eshu-hq/eshu-sdk/collector", "v0.5.0"},
			{"github.com/eshu-hq/eshu-sdk/factschema", "v0.2.0"},
			{"github.com/eshu-hq/eshu-sdk/otel", "v0.1.0"},
			{"github.com/eshu-hq/eshu-sdk/runtimecontract", "v0.5.0"},
			{"golang.org/x/mod", "v0.43.0-0.20260101000000-abcdef123456"},
		} {
			if isForbiddenEshuVersion(tc.mod, tc.ver) {
				t.Errorf("isForbiddenEshuVersion(%q, %q) = true, want false", tc.mod, tc.ver)
			}
		}
	})

	t.Run("go_mod_pins_only_ga_eshu_releases", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile("go.mod")
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		reqs := parseGoModRequires(string(raw))
		eshuCount := 0
		for _, req := range reqs {
			if isEshuModulePath(req.Module) {
				eshuCount++
				if isForbiddenEshuVersion(req.Module, req.Version) {
					t.Errorf("go.mod pins non-GA eshu module %s %s", req.Module, req.Version)
				}
			}
		}
		if eshuCount < 4 {
			t.Fatalf("checked %d github.com/eshu-hq/eshu-* requires in go.mod, want >= 4", eshuCount)
		}
	})
}

func TestNoDatabaseDriverOrTreeSitterImports(t *testing.T) {
	t.Parallel()

	t.Run("seeded_classifiers", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{
			"github.com/jackc/pgx/v5",
			"github.com/lib/pq",
			"github.com/mattn/go-sqlite3",
			"modernc.org/sqlite",
			"github.com/neo4j/neo4j-go-driver/v5/neo4j",
			"database/sql/driver",
		} {
			if !isForbiddenDatabaseDriverPath(path) {
				t.Errorf("isForbiddenDatabaseDriverPath(%q) = false, want true", path)
			}
		}
		for _, path := range []string{
			"github.com/tree-sitter/go-tree-sitter",
			"github.com/eshu-hq/tree-sitter-elixir",
		} {
			if !isForbiddenTreeSitterPath(path) {
				t.Errorf("isForbiddenTreeSitterPath(%q) = false, want true", path)
			}
		}
	})

	t.Run("go_mod_and_sources_clean", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile("go.mod")
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		for _, req := range parseGoModRequires(string(raw)) {
			if isForbiddenDatabaseDriverPath(req.Module) {
				t.Errorf("go.mod requires forbidden database driver %s %s", req.Module, req.Version)
			}
			if isForbiddenTreeSitterPath(req.Module) {
				t.Errorf("go.mod requires forbidden tree-sitter dependency %s %s", req.Module, req.Version)
			}
		}
		fset := token.NewFileSet()
		var violations []string
		walkRepoGoFiles(t, func(path, rel string) error {
			file, err := goparser.ParseFile(fset, path, nil, goparser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
				if unquoteErr != nil {
					continue
				}
				if isForbiddenDatabaseDriverPath(importPath) || isForbiddenTreeSitterPath(importPath) {
					violations = append(violations, rel+": "+importPath)
				}
			}
			return nil
		})
		if len(violations) > 0 {
			sort.Strings(violations)
			t.Fatalf("forbidden imports found:\n  %s", strings.Join(violations, "\n  "))
		}
	})
}

const maxNonTestGoFilesPerDir = 40

func TestDirectoryCap40NonTestGoFiles(t *testing.T) {
	t.Parallel()

	counts := make(map[string]int)
	walkRepoGoFiles(t, func(_ string, rel string) error {
		if strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		counts[filepath.ToSlash(filepath.Dir(rel))]++
		return nil
	})
	if len(counts) < 5 {
		t.Fatalf("scanned %d Go package directories, want >= 5", len(counts))
	}
	var violations []string
	for dir, count := range counts {
		if count > maxNonTestGoFilesPerDir {
			violations = append(violations, dir+": "+strconv.Itoa(count)+" non-test .go files (cap "+strconv.Itoa(maxNonTestGoFilesPerDir)+")")
		}
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("directories exceed %d non-test .go file cap:\n  %s", maxNonTestGoFilesPerDir, strings.Join(violations, "\n  "))
	}
}

const maxGoFileLines = 500

func TestFileCap500LinesAndSPDXHeaders(t *testing.T) {
	t.Parallel()

	var lineViolations []string
	var spdxViolations []string
	scanned := walkRepoGoFiles(t, func(path, rel string) error {
		raw, err := os.ReadFile(path) // #nosec G304 -- walks Go source files within repo root.
		if err != nil {
			return err
		}
		content := string(raw)
		if !strings.HasPrefix(content, "// SPDX-License-Identifier: MIT\n") {
			spdxViolations = append(spdxViolations, rel)
		}
		lines := strings.Count(content, "\n")
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			lines++
		}
		if lines > maxGoFileLines {
			lineViolations = append(lineViolations, rel+": "+strconv.Itoa(lines)+" lines (cap "+strconv.Itoa(maxGoFileLines)+")")
		}
		return nil
	})
	if scanned < 40 {
		t.Fatalf("scanned %d .go files, want >= 40", scanned)
	}
	if len(lineViolations) > 0 {
		sort.Strings(lineViolations)
		t.Fatalf(".go files exceed %d-line cap:\n  %s", maxGoFileLines, strings.Join(lineViolations, "\n  "))
	}
	if len(spdxViolations) > 0 {
		sort.Strings(spdxViolations)
		t.Fatalf(".go files missing MIT SPDX header:\n  %s", strings.Join(spdxViolations, "\n  "))
	}
}
