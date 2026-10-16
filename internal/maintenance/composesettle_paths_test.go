/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package maintenance_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestComposeRefreshHasOneCompletion holds both Compose refresh paths to the one completion. The
// manual refresh settles in the workloads handler's runRefresh after its 202, the scheduled one in
// the runner's applyComposeTarget; each must call SettleComposeRefresh, and nothing outside it may
// write a Compose refresh's history on its own, or the re-check that keeps the cached check honest
// would run on one path and silently not on the other.
func TestComposeRefreshHasOneCompletion(t *testing.T) {
	t.Parallel()

	settlers := map[string]string{
		filepath.Join("..", "api", "workloads", "refresh.go"): "runRefresh",
		"compose.go": "applyComposeTarget",
	}

	for path, funcName := range settlers {
		fn := findFunc(t, path, funcName)
		if fn == nil {
			t.Errorf("%s: no function %s", path, funcName)

			continue
		}

		if !callsMethod(fn, "SettleComposeRefresh") {
			t.Errorf("%s: %s does not call SettleComposeRefresh", path, funcName)
		}

		if callsMethod(fn, "RecordDispatch") {
			t.Errorf(
				"%s: %s writes history itself instead of through the completion",
				path,
				funcName,
			)
		}
	}

	root := ".."

	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") ||
			strings.HasSuffix(path, "_test.go") || filepath.Base(path) == "composesettle.go" ||
			filepath.Base(path) == "refresh.go" &&
				filepath.Base(filepath.Dir(path)) == "maintenance" {
			return err
		}

		file := parseFile(t, path)
		if !reachesRefresher(file) {
			return nil
		}

		ast.Inspect(file, func(node ast.Node) bool {
			if recordsDispatch(node) {
				t.Errorf(
					"%s calls RecordDispatch directly; settle through SettleComposeRefresh",
					path,
				)
			}

			return true
		})

		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk sources: %v", walkErr)
	}
}

// reachesRefresher reports whether a file can call the Refresher at all: it is this package, or it
// imports it.
func reachesRefresher(file *ast.File) bool {
	if file.Name.Name == "maintenance" {
		return true
	}

	for _, spec := range file.Imports {
		if strings.Trim(
			spec.Path.Value,
			`"`,
		) == "github.com/leinardi/runhold/internal/maintenance" {
			return true
		}
	}

	return false
}

func parseFile(t *testing.T, path string) *ast.File {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	return file
}

func findFunc(t *testing.T, path, name string) *ast.FuncDecl {
	t.Helper()

	for _, decl := range parseFile(t, path).Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == name {
			return fn
		}
	}

	return nil
}

func callsMethod(fn *ast.FuncDecl, method string) bool {
	found := false

	ast.Inspect(fn, func(node ast.Node) bool {
		if isMethodCall(node, method) {
			found = true
		}

		return !found
	})

	return found
}

// recordsDispatch reports a RecordDispatch call handed a DispatchRecord literal — the refresher's
// history write. The notifier's own RecordDispatch takes something else and is not matched.
func recordsDispatch(node ast.Node) bool {
	call, ok := node.(*ast.CallExpr)
	if !ok || !isMethodCall(call, "RecordDispatch") {
		return false
	}

	for _, arg := range call.Args {
		unary, ok := arg.(*ast.UnaryExpr)
		if !ok {
			continue
		}

		lit, ok := unary.X.(*ast.CompositeLit)
		if !ok {
			continue
		}

		switch typ := lit.Type.(type) {
		case *ast.Ident:
			if typ.Name == "DispatchRecord" {
				return true
			}
		case *ast.SelectorExpr:
			if typ.Sel.Name == "DispatchRecord" {
				return true
			}
		}
	}

	return false
}

func isMethodCall(node ast.Node, method string) bool {
	call, ok := node.(*ast.CallExpr)
	if !ok {
		return false
	}

	sel, ok := call.Fun.(*ast.SelectorExpr)

	return ok && sel.Sel.Name == method
}
