// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
)

// apiListings holds the exported surface of the kernel, one file for each package. A change to it
// shows up in review, which is how two people working at once notice that they are pulling an
// interface apart.
const apiListings = "docs/adr/kernel-api"

func checkAPI(update bool) (string, []string) {
	files, err := load(kernelDir)
	if err != nil {
		return "", []string{err.Error()}
	}
	packages := make(map[string][]source)
	for _, f := range files {
		if !f.test() {
			packages[path.Dir(f.path)] = append(packages[path.Dir(f.path)], f)
		}
	}
	var problems []string
	current := make(map[string]bool)
	for _, dir := range slices.Sorted(maps.Keys(packages)) {
		if !slices.Contains(supportDirs, path.Base(dir)) && dir != kernelDir && !declaresAPI(packages[dir]) {
			problems = append(problems, dir+": an area publishes exactly one interface, named API, and a function New that returns it")
		}
		lines, undocumented := exported(packages[dir])
		problems = append(problems, undocumented...)
		name := apiListings + "/" + path.Base(dir) + ".txt"
		current[path.Base(name)] = true
		listing := fmt.Sprintf("The exported API of %s. Written by: go run ./tools/kernelgate -update\n\n%s\n", dir, strings.Join(lines, "\n"))
		if update {
			if err := os.WriteFile(name, []byte(listing), 0o644); err != nil {
				problems = append(problems, err.Error())
			}
		}
		committed, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(bytes.ReplaceAll(committed, []byte("\r\n"), []byte("\n")), []byte(listing)) {
			problems = append(problems, name+" is out of date: run go run ./tools/kernelgate -update and review the difference")
		}
	}
	if len(only) == 0 {
		entries, err := os.ReadDir(apiListings)
		if err != nil {
			return "", append(problems, err.Error())
		}
		for _, entry := range entries {
			if !current[entry.Name()] {
				problems = append(problems, apiListings+"/"+entry.Name()+" describes a package that is gone: delete it")
			}
		}
	}
	return fmt.Sprintf("%d packages", len(packages)), problems
}

func declaresAPI(files []source) bool {
	hasInterface, hasNew := false, false
	for _, f := range files {
		for _, decl := range f.file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "New" && d.Type.Results != nil && len(d.Type.Results.List) == 1 {
					result, ok := d.Type.Results.List[0].Type.(*ast.Ident)
					hasNew = ok && result.Name == "API"
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if t, ok := spec.(*ast.TypeSpec); ok && t.Name.Name == "API" {
						_, hasInterface = t.Type.(*ast.InterfaceType)
					}
				}
			}
		}
	}
	return hasInterface && hasNew
}

// exported returns the exported declarations of a package without comments or bodies, and the
// ones that lack a doc comment.
func exported(files []source) (lines, undocumented []string) {
	for _, f := range files {
		for _, decl := range f.file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() || !exportedReceiver(d) {
					continue
				}
				if d.Doc == nil {
					undocumented = append(undocumented, fmt.Sprintf("%s: %s has no doc comment", f.at(d.Pos()), d.Name.Name))
				}
				lines = append(lines, render(f.set, &ast.FuncDecl{Recv: d.Recv, Name: d.Name, Type: d.Type}))
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					line, documented := renderSpec(f.set, d.Tok, spec)
					if line == "" {
						continue
					}
					if !documented && d.Doc == nil {
						undocumented = append(undocumented, fmt.Sprintf("%s: %s has no doc comment", f.at(spec.Pos()), line))
					}
					lines = append(lines, line)
				}
			}
		}
	}
	slices.Sort(lines)
	return lines, undocumented
}

func renderSpec(set *token.FileSet, tok token.Token, spec ast.Spec) (line string, documented bool) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		if !s.Name.IsExported() {
			return "", true
		}
		clean := *s
		clean.Doc, clean.Comment = nil, nil
		return "type " + render(set, &clean), s.Doc != nil
	case *ast.ValueSpec:
		var names []string
		for _, name := range s.Names {
			if name.IsExported() {
				names = append(names, name.Name)
			}
		}
		if len(names) == 0 {
			return "", true
		}
		return tok.String() + " " + strings.Join(names, ", "), s.Doc != nil
	}
	return "", true
}

func exportedReceiver(d *ast.FuncDecl) bool {
	if d.Recv == nil {
		return true
	}
	receiver := d.Recv.List[0].Type
	if star, ok := receiver.(*ast.StarExpr); ok {
		receiver = star.X
	}
	if generic, ok := receiver.(*ast.IndexExpr); ok {
		receiver = generic.X
	}
	name, ok := receiver.(*ast.Ident)
	return ok && name.IsExported()
}

func render(set *token.FileSet, node any) string {
	var out bytes.Buffer
	if err := (&printer.Config{Mode: printer.TabIndent}).Fprint(&out, set, node); err != nil {
		return err.Error()
	}
	return out.String()
}
