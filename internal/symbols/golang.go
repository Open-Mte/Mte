package symbols

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
)

// Parse the unsaved buffer, using partial declarations while typing. Walk only
// file declarations and type members, leaving out locals and function bodies.
func scanGo(ctx context.Context, src Source, add func(Symbol)) {
	if ctx.Err() != nil {
		return
	}
	files := token.NewFileSet()
	text := src.String()
	file, _ := parser.ParseFile(files, "", text, parser.SkipObjectResolution)
	first := 1
	if !file.Package.IsValid() && ctx.Err() == nil {
		// A pasted fragment can lack the package clause required by ParseFile.
		file, _ = parser.ParseFile(files, "", "package fragment\n"+text, parser.SkipObjectResolution)
		first++
	}
	emit := func(id *ast.Ident, kind, container string) {
		if id == nil || id.Name == "_" || !id.Pos().IsValid() || ctx.Err() != nil {
			return
		}
		// Ignore //line directives: the editor displays the physical source.
		p := files.PositionFor(id.Pos(), false)
		add(Symbol{Name: id.Name, Kind: kind, Container: container, Line: p.Line - first, Column: p.Column - 1})
	}
	for _, decl := range file.Decls {
		if ctx.Err() != nil {
			return
		}
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil && len(d.Recv.List) != 0 {
				if recv := goTypeName(d.Recv.List[0].Type); recv != nil {
					emit(d.Name, "method", recv.Name)
					continue
				}
			}
			emit(d.Name, "function", "")
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if ctx.Err() != nil {
					return
				}
				switch s := spec.(type) {
				case *ast.ValueSpec:
					kind := "variable"
					if d.Tok == token.CONST {
						kind = "constant"
					}
					for _, name := range s.Names {
						emit(name, kind, "")
					}
				case *ast.TypeSpec:
					scanGoType(s, emit)
				}
			}
		}
	}
}

func scanGoType(s *ast.TypeSpec, emit func(*ast.Ident, string, string)) {
	switch t := ast.Unparen(s.Type).(type) {
	case *ast.StructType:
		emit(s.Name, "struct", "")
		for _, field := range t.Fields.List {
			if len(field.Names) == 0 {
				emit(goTypeName(field.Type), "field", s.Name.Name)
			}
			for _, name := range field.Names {
				emit(name, "field", s.Name.Name)
			}
		}
	case *ast.InterfaceType:
		emit(s.Name, "interface", "")
		for _, method := range t.Methods.List {
			for _, name := range method.Names {
				emit(name, "method", s.Name.Name)
			}
		}
	default:
		emit(s.Name, "type", "")
	}
}

// Use the base name of a generic receiver or embedded field, e.g. *Box[T].
func goTypeName(expr ast.Expr) *ast.Ident {
	for {
		switch t := ast.Unparen(expr).(type) {
		case *ast.Ident:
			return t
		case *ast.SelectorExpr:
			return t.Sel
		case *ast.StarExpr:
			expr = t.X
		case *ast.IndexExpr:
			expr = t.X
		case *ast.IndexListExpr:
			expr = t.X
		default:
			return nil
		}
	}
}
