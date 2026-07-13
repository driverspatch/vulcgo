// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// analyzer_test.go - юнит-тесты логики линтера без analysistest (который
// требует GOPATH-установки x/tools). Парсим исходники через go/parser

package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func runChecks(src string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, 0)
	if err != nil {
		return []string{"parse error: " + err.Error()}
	}
	var msgs []string
	report := func(_ *ast.CallExpr, msg string) { msgs = append(msgs, msg) }
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		checkCreateClose(report, fn)
		checkFrameBalance(report, fn)
	}
	return msgs
}

func TestLeakCreate(t *testing.T) {
	src := `
package a
import "github.com/org-fe/vulcgo/gpu"
func bad() {
	dev, _ := gpu.New(gpu.Config{})
	_ = dev
}`
	msgs := runChecks(src)
	if !containsMsg(msgs, "без defer Close") {
		t.Fatalf("ожидали предупреждение об утечке, got %v", msgs)
	}
}

func TestFrameNoEnd(t *testing.T) {
	src := `
package a
import "github.com/org-fe/vulcgo/gpu"
func bad() {
	dev, _ := gpu.New(gpu.Config{})
	defer dev.Close()
	dev.Begin()
}`
	msgs := runChecks(src)
	if !containsMsg(msgs, "без парного End") {
		t.Fatalf("ожидали предупреждение о незакрытом кадре, got %v", msgs)
	}
}

func TestGood(t *testing.T) {
	src := `
package a
import (
	"github.com/org-fe/vulcgo/gpu"
	"github.com/org-fe/vulcgo/graph"
)
func good() {
	dev, _ := gpu.New(gpu.Config{})
	defer dev.Close()
	f, _ := dev.Begin()
	_ = f.End()
}
func goodGraph() {
	dev, _ := gpu.New(gpu.Config{})
	defer dev.Close()
	g, _ := graph.New(dev)
	_ = g.End()
}`
	msgs := runChecks(src)
	if len(msgs) != 0 {
		t.Fatalf("хороший код не должен давать предупреждений, got %v", msgs)
	}
}

func containsMsg(msgs []string, sub string) bool {
	for _, m := range msgs {
		if strings.Contains(m, sub) {
			return true
		}
	}
	return false
}
