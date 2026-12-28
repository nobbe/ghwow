// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Allod Solutions AB

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
)

// funcInfo is one top-level function or method with its cognitive
// complexity and line range.
type funcInfo struct {
	name       string // "Name" or "Recv.Name"
	start, end int
	complexity int
}

// parseFuncs parses a Go source file and returns the cognitive complexity
// of each top-level function, following SonarSource's definition (the same
// one gocognit implements): +1 for each break in linear flow (if, else if,
// else, switch, select, for, goto, labeled break/continue, each sequence
// of like boolean operators, recursion), plus the current nesting depth
// for the structures that nest (if, switch, select, for, and function
// literals, which nest without an increment of their own).
func parseFuncs(filename string, src []byte) ([]funcInfo, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []funcInfo
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		name := fd.Name.Name
		if fd.Recv != nil && len(fd.Recv.List) > 0 {
			name = recvName(fd.Recv.List[0].Type) + "." + name
		}
		v := &cogVisitor{name: fd.Name.Name}
		v.block(fd.Body, 0)
		out = append(out, funcInfo{
			name:       name,
			start:      fset.Position(fd.Pos()).Line,
			end:        fset.Position(fd.End()).Line,
			complexity: v.total,
		})
	}
	return out, nil
}

func recvName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvName(t.X)
	case *ast.ParenExpr:
		return recvName(t.X)
	case *ast.IndexExpr:
		return recvName(t.X)
	case *ast.IndexListExpr:
		return recvName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return "?"
}

type cogVisitor struct {
	name  string
	total int
}

func (v *cogVisitor) block(b *ast.BlockStmt, nesting int) {
	if b == nil {
		return
	}
	for _, s := range b.List {
		v.stmt(s, nesting)
	}
}

func (v *cogVisitor) stmt(s ast.Stmt, nesting int) {
	switch s := s.(type) {
	case *ast.IfStmt:
		v.total += 1 + nesting
		v.ifChain(s, nesting)
	case *ast.ForStmt:
		v.total += 1 + nesting
		v.stmtOpt(s.Init, nesting)
		v.expr(s.Cond, nesting)
		v.stmtOpt(s.Post, nesting)
		v.block(s.Body, nesting+1)
	case *ast.RangeStmt:
		v.total += 1 + nesting
		v.expr(s.X, nesting)
		v.block(s.Body, nesting+1)
	case *ast.SwitchStmt:
		v.total += 1 + nesting
		v.stmtOpt(s.Init, nesting)
		v.expr(s.Tag, nesting)
		v.clauses(s.Body, nesting+1)
	case *ast.TypeSwitchStmt:
		v.total += 1 + nesting
		v.stmtOpt(s.Init, nesting)
		v.stmtOpt(s.Assign, nesting)
		v.clauses(s.Body, nesting+1)
	case *ast.SelectStmt:
		v.total += 1 + nesting
		v.clauses(s.Body, nesting+1)
	case *ast.BranchStmt:
		if s.Tok == token.GOTO || s.Label != nil {
			v.total++
		}
	case *ast.LabeledStmt:
		v.stmt(s.Stmt, nesting)
	case *ast.BlockStmt:
		v.block(s, nesting)
	default:
		// Plain statements: only their expressions can add complexity
		// (boolean operator sequences, recursion, function literals).
		ast.Inspect(s, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				v.expr(e, nesting)
				return false
			}
			return true
		})
	}
}

func (v *cogVisitor) stmtOpt(s ast.Stmt, nesting int) {
	if s != nil {
		v.stmt(s, nesting)
	}
}

// ifChain walks an if statement's condition and bodies. "else if" and
// "else" each add +1 without a nesting increment.
func (v *cogVisitor) ifChain(s *ast.IfStmt, nesting int) {
	v.stmtOpt(s.Init, nesting)
	v.expr(s.Cond, nesting)
	v.block(s.Body, nesting+1)
	switch e := s.Else.(type) {
	case *ast.IfStmt:
		v.total++
		v.ifChain(e, nesting)
	case *ast.BlockStmt:
		v.total++
		v.block(e, nesting+1)
	}
}

func (v *cogVisitor) clauses(b *ast.BlockStmt, nesting int) {
	for _, c := range b.List {
		switch c := c.(type) {
		case *ast.CaseClause:
			for _, e := range c.List {
				v.expr(e, nesting)
			}
			for _, s := range c.Body {
				v.stmt(s, nesting)
			}
		case *ast.CommClause:
			v.stmtOpt(c.Comm, nesting)
			for _, s := range c.Body {
				v.stmt(s, nesting)
			}
		}
	}
}

// expr adds boolean operator sequences, direct recursion, and the bodies of
// function literals (which nest one level deeper).
func (v *cogVisitor) expr(e ast.Expr, nesting int) {
	if e == nil {
		return
	}
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			v.block(n.Body, nesting+1)
			return false
		case *ast.BinaryExpr:
			if n.Op == token.LAND || n.Op == token.LOR {
				v.total += boolSequences(n)
				v.boolOperands(n, nesting)
				return false
			}
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && id.Name == v.name {
				v.total++
			}
		}
		return true
	})
}

// boolOperands recurses into the non-boolean leaves of a && / || tree.
func (v *cogVisitor) boolOperands(e ast.Expr, nesting int) {
	if b, ok := unparen(e).(*ast.BinaryExpr); ok && (b.Op == token.LAND || b.Op == token.LOR) {
		v.boolOperands(b.X, nesting)
		v.boolOperands(b.Y, nesting)
		return
	}
	v.expr(e, nesting)
}

// boolSequences counts runs of like operators in a flattened && / || tree:
// "a && b && c" is 1, "a && b || c" is 2.
func boolSequences(e ast.Expr) int {
	var ops []token.Token
	var flatten func(ast.Expr)
	flatten = func(e ast.Expr) {
		if b, ok := unparen(e).(*ast.BinaryExpr); ok && (b.Op == token.LAND || b.Op == token.LOR) {
			flatten(b.X)
			ops = append(ops, b.Op)
			flatten(b.Y)
		}
	}
	flatten(e)
	n := 0
	for i, op := range ops {
		if i == 0 || op != ops[i-1] {
			n++
		}
	}
	return n
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}
