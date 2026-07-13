// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// analyzer.go - go/analysis анализатор. Ловит типовые ошибки применения
// vulcgo/gpu на этапе go vet
//
// Логика вынесена в чистые функции (checkCreateClose/checkFrameBalance),
// принимающие *ast.File и report-колбэк, чтобы покрываться юнит-тестами
// без analysistest (который требует GOPATH-установки x/tools)

package lint

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
)

// Analyzer проверяет корректность использования vulcgo
var Analyzer = &analysis.Analyzer{
	Name:     "vulcgo",
	Doc:      "проверяет типовые ошибки использования vulcgo: gpu.New/graph.New без Close, Begin без End",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      run,
}

func run(pass *analysis.Pass) (interface{}, error) {
	report := func(call *ast.CallExpr, msg string) {
		pass.Reportf(call.Pos(), "%s", msg)
	}
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	insp.Preorder([]ast.Node{(*ast.FuncDecl)(nil)}, func(n ast.Node) {
		fn := n.(*ast.FuncDecl)
		if fn.Body == nil {
			return
		}
		checkCreateClose(report, fn)
		checkFrameBalance(report, fn)
	})
	return nil, nil
}

type reportFunc func(pos *ast.CallExpr, msg string)

// checkCreateClose: gpu.New/graph.New должен быть с defer Close
func checkCreateClose(report reportFunc, fn *ast.FuncDecl) {
	hasCreate := false
	hasClose := false
	var createCall *ast.CallExpr

	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if isPkgCall(sel, "gpu", "New") || isPkgCall(sel, "graph", "New") {
			hasCreate = true
			createCall = call
			return true
		}
		if isMethodCall(sel, "Close") {
			hasClose = true
		}
		return true
	})

	if hasCreate && !hasClose {
		report(createCall, "gpu.New/graph.New без defer Close: устройство утечёт")
	}
}

// checkFrameBalance: dev.Begin() должен быть с Frame.End() в той же функции
func checkFrameBalance(report reportFunc, fn *ast.FuncDecl) {
	begin := 0
	end := 0
	var beginCall *ast.CallExpr

	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if isPkgCall(sel, "dev", "Begin") {
			begin++
			if beginCall == nil {
				beginCall = call
			}
		}
		if isMethodCall(sel, "End") {
			end++
		}
		return true
	})

	if begin > 0 && end < begin {
		report(beginCall, "Frame.Begin без парного End: кадр не завершится")
	}
}

func isPkgCall(sel *ast.SelectorExpr, pkg, method string) bool {
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return id.Name == pkg && sel.Sel.Name == method
}

func isMethodCall(sel *ast.SelectorExpr, method string) bool {
	return sel.Sel.Name == method
}
