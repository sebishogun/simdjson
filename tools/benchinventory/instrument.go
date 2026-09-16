package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const leafMarker = "BENCH_INVENTORY "

// This deliberately supports a small, inspectable subset of benchmark
// delegation. A benchmark handle may be used directly, passed to a known local
// *testing.B/testing.TB helper, or captured by a directly called local closure.
// Aliasing, dynamic callbacks, escaping handles, and mixed parent/timed work
// fail before building. Leaves retain their original bodies after an immediate
// Skip, so the overlay preserves normal type checking without executing them.
type source struct {
	path    string
	file    *ast.File
	testing string
}
type function struct {
	name       string
	src        *source
	typ        *ast.FuncType
	body       *ast.BlockStmt
	params     []*ast.Ident
	handles    map[*ast.Object]string
	calls      []*function
	children   []*function
	errs       []error
	timed      bool
	parent     bool
	usesHandle bool
}
type guard struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Function string `json:"function"`
	Mode     string `json:"mode"`
}
type instrumented struct {
	Files   map[string][]byte
	Entries []string
	Guards  []guard
}
type analyzer struct {
	fset     *token.FileSet
	sources  []*source
	funcs    []*function
	nodes    map[ast.Node]*function
	names    map[string]*function
	bindings map[*ast.Object]*function
	assigns  map[*ast.Object]int
	handles  map[*ast.Object]string
	parents  map[ast.Node]ast.Node
}

func benchmarkName(name string) bool {
	if !strings.HasPrefix(name, "Benchmark") {
		return false
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimPrefix(name, "Benchmark"))
	return r == utf8.RuneError || !unicode.IsLower(r)
}

func instrument(files map[string][]byte, suite string) (*instrumented, error) {
	a := &analyzer{fset: token.NewFileSet(), nodes: map[ast.Node]*function{}, names: map[string]*function{}, bindings: map[*ast.Object]*function{}, assigns: map[*ast.Object]int{}, handles: map[*ast.Object]string{}, parents: map[ast.Node]ast.Node{}}
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		f, err := parser.ParseFile(a.fset, path, files[path], parser.ParseComments)
		if err != nil {
			return nil, err
		}
		s := &source{path: path, file: f}
		for _, im := range f.Imports {
			if im.Path.Value == `"testing"` {
				s.testing = "testing"
				if im.Name != nil {
					s.testing = im.Name.Name
				}
				if s.testing == "." {
					return nil, fmt.Errorf("%s: dot import of testing is unsupported", path)
				}
			}
		}
		a.sources = append(a.sources, s)
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return false
			}
			if len(stack) > 0 {
				a.parents[n] = stack[len(stack)-1]
			}
			stack = append(stack, n)
			switch n := n.(type) {
			case *ast.FuncDecl:
				fn := a.add(s, n, n.Name.Name, n.Type, n.Body)
				if n.Recv == nil {
					a.names[f.Name.Name+"."+n.Name.Name] = fn
				}
				if n.Name.Name == "TestMain" {
					fn.errs = append(fn.errs, fmt.Errorf("custom TestMain is unsupported"))
				}
			case *ast.FuncLit:
				a.add(s, n, fmt.Sprintf("callback@%d", a.fset.Position(n.Pos()).Line), n.Type, n.Body)
			}
			return true
		})
	}
	// Resolve only immutable direct function bindings. Reassignment or storing a
	// benchmark closure in a table/interface is not silently guessed at.
	for _, s := range a.sources {
		ast.Inspect(s.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Obj != nil {
						a.assigns[id.Obj]++
						if len(n.Lhs) == len(n.Rhs) {
							if fn := a.nodes[n.Rhs[i]]; fn != nil {
								a.bindings[id.Obj] = fn
							}
						}
					}
				}
			case *ast.ValueSpec:
				for i, id := range n.Names {
					if id.Obj != nil && len(n.Values) == len(n.Names) {
						a.assigns[id.Obj]++
						if fn := a.nodes[n.Values[i]]; fn != nil {
							a.bindings[id.Obj] = fn
						}
					}
				}
			}
			return true
		})
	}
	for _, fn := range a.funcs {
		a.scan(fn)
	}
	// Propagate child creation through ordinary local helper calls, keeping
	// b.Run callbacks as separate nodes in the benchmark tree.
	for changed := true; changed; {
		changed = false
		for _, fn := range a.funcs {
			for _, callee := range fn.calls {
				if callee.parent && !fn.parent {
					fn.parent = true
					changed = true
				}
				if callee.timed && !fn.timed {
					fn.timed = true
					changed = true
				}
				if callee.usesHandle && !fn.usesHandle {
					fn.usesHandle = true
					changed = true
				}
			}
		}
	}
	var entries []*function
	for _, fn := range a.funcs {
		decl, ok := a.parents[fn.typ].(*ast.FuncDecl)
		if !ok || decl.Recv != nil || !strings.HasSuffix(fn.src.path, "_test.go") {
			continue
		}
		if fn.name == "TestMain" {
			return nil, fmt.Errorf("%s: custom TestMain is unsupported for guarded inventory", fn.src.path)
		}
		if !benchmarkName(fn.name) {
			continue
		}
		if suite != "root" && fn.name == "BenchmarkCPPPeer" {
			continue
		}
		if !a.callback(fn) {
			return nil, fmt.Errorf("%s: unsupported benchmark signature %s", fn.src.path, fn.name)
		}
		entries = append(entries, fn)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no benchmark entries found")
	}
	visited := map[*function]bool{}
	var visit func(*function) error
	visit = func(fn *function) error {
		if visited[fn] {
			return nil
		}
		visited[fn] = true
		if len(fn.errs) > 0 {
			return fmt.Errorf("%s:%d (%s): %w", fn.src.path, a.fset.Position(fn.body.Pos()).Line, fn.name, fn.errs[0])
		}
		if fn.parent && fn.timed {
			return fmt.Errorf("%s (%s): parent also performs timed benchmark work", fn.src.path, fn.name)
		}
		if err := a.checkEscapes(fn); err != nil {
			return err
		}
		for _, callee := range append(append([]*function{}, fn.calls...), fn.children...) {
			if err := visit(callee); err != nil {
				return err
			}
		}
		return nil
	}
	for _, fn := range entries {
		if err := visit(fn); err != nil {
			return nil, err
		}
	}
	res := &instrumented{Files: map[string][]byte{}}
	guarded := map[*function]bool{}
	var addGuard func(*function)
	addGuard = func(fn *function) {
		if guarded[fn] {
			return
		}
		guarded[fn] = true
		b := fn.params[0].Name
		mode, statement := "leaf-skip", b+`.Skip("`+leafMarker+`"+`+b+`.Name())`
		if fn.parent {
			mode, statement = "parent-stop-timer", b+`.StopTimer()`
		}
		parsed, err := parser.ParseExpr("func(){" + statement + "}")
		if err != nil {
			panic(err)
		}
		stmt := parsed.(*ast.FuncLit).Body.List[0]
		fn.body.List = append([]ast.Stmt{stmt}, fn.body.List...)
		res.Guards = append(res.Guards, guard{fn.src.path, a.fset.Position(fn.body.Pos()).Line, fn.name, mode})
	}
	for _, fn := range entries {
		res.Entries = append(res.Entries, fn.name)
		addGuard(fn)
	}
	for fn := range visited {
		for _, child := range fn.children {
			addGuard(child)
		}
	}
	sort.Strings(res.Entries)
	sort.Slice(res.Guards, func(i, j int) bool {
		if res.Guards[i].File == res.Guards[j].File {
			return res.Guards[i].Line < res.Guards[j].Line
		}
		return res.Guards[i].File < res.Guards[j].File
	})
	changedFiles := map[*source]bool{}
	for fn := range guarded {
		changedFiles[fn.src] = true
	}
	for _, s := range a.sources {
		if !changedFiles[s] {
			continue
		}
		var out bytes.Buffer
		if err := format.Node(&out, a.fset, s.file); err != nil {
			return nil, err
		}
		// Reparse the bytes that will be compiled and verify every guard at
		// its function's first statement. Formatting cannot add/remove
		// functions here: injected guards contain only ordinary calls.
		expected := map[int]guardSpec{}
		index := 0
		for _, fn := range a.funcs {
			if fn.src != s {
				continue
			}
			if guarded[fn] {
				expected[index] = guardSpec{fn.params[0].Name, fn.parent}
			}
			index++
		}
		if err := verifyGuards(s.path, out.Bytes(), index, expected); err != nil {
			return nil, err
		}
		res.Files[s.path] = out.Bytes()
	}
	return res, nil
}

type guardSpec struct {
	receiver string
	parent   bool
}

func verifyGuards(path string, data []byte, functions int, expected map[int]guardSpec) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, data, 0)
	if err != nil {
		return err
	}
	index := 0
	ast.Inspect(file, func(n ast.Node) bool {
		var body *ast.BlockStmt
		switch n := n.(type) {
		case *ast.FuncDecl:
			body = n.Body
		case *ast.FuncLit:
			body = n.Body
		default:
			return true
		}
		spec, check := expected[index]
		index++
		if !check || err != nil {
			return true
		}
		valid := false
		if body != nil && len(body.List) > 0 {
			if expr, ok := body.List[0].(*ast.ExprStmt); ok {
				if call, ok := expr.X.(*ast.CallExpr); ok {
					if spec.parent {
						valid = receiverCall(call, spec.receiver, "StopTimer") && len(call.Args) == 0
					} else if receiverCall(call, spec.receiver, "Skip") && len(call.Args) == 1 {
						if add, ok := call.Args[0].(*ast.BinaryExpr); ok && add.Op == token.ADD {
							if literal, ok := add.X.(*ast.BasicLit); ok && literal.Kind == token.STRING {
								value, e := strconv.Unquote(literal.Value)
								if name, ok := add.Y.(*ast.CallExpr); ok {
									valid = e == nil && value == leafMarker && receiverCall(name, spec.receiver, "Name") && len(name.Args) == 0
								}
							}
						}
					}
				}
			}
		}
		if !valid {
			err = fmt.Errorf("%s: missing verified first-statement inventory guard at function %d", path, index-1)
		}
		return true
	})
	if err != nil {
		return err
	}
	if index != functions {
		return fmt.Errorf("%s: function inventory changed during instrumentation", path)
	}
	return nil
}
func receiverCall(call *ast.CallExpr, receiver, method string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != method {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == receiver
}

func (a *analyzer) add(s *source, node ast.Node, name string, typ *ast.FuncType, body *ast.BlockStmt) *function {
	fn := &function{name: name, src: s, typ: typ, body: body, handles: map[*ast.Object]string{}}
	if typ.Params != nil {
		for _, field := range typ.Params.List {
			kind := ""
			t := field.Type
			if star, ok := t.(*ast.StarExpr); ok {
				t = star.X
				kind = "*"
			}
			if sel, ok := t.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == s.testing && ((kind == "*" && sel.Sel.Name == "B") || (kind == "" && sel.Sel.Name == "TB")) {
					kind += sel.Sel.Name
				} else {
					kind = ""
				}
			} else {
				kind = ""
			}
			for _, id := range field.Names {
				fn.params = append(fn.params, id)
				if kind != "" && id.Obj != nil {
					fn.handles[id.Obj] = kind
					a.handles[id.Obj] = kind
				}
			}
		}
	}
	a.nodes[node] = fn
	a.funcs = append(a.funcs, fn)
	return fn
}
func (a *analyzer) callback(fn *function) bool {
	return fn != nil && fn.body != nil && len(fn.params) == 1 && fn.handles[fn.params[0].Obj] == "*B" && (fn.typ.Results == nil || len(fn.typ.Results.List) == 0)
}
func (a *analyzer) resolve(fn *function, expr ast.Expr) *function {
	if p, ok := expr.(*ast.ParenExpr); ok {
		return a.resolve(fn, p.X)
	}
	if f := a.nodes[expr]; f != nil {
		return f
	}
	if id, ok := expr.(*ast.Ident); ok {
		if id.Obj != nil {
			if decl, ok := id.Obj.Decl.(*ast.FuncDecl); ok {
				return a.nodes[decl]
			}
			if f := a.bindings[id.Obj]; f != nil && a.assigns[id.Obj] == 1 {
				return f
			}
			return nil
		}
		return a.names[fn.src.file.Name.Name+"."+id.Name]
	}
	return nil
}
func walkBody(fn *function, visit func(ast.Node)) {
	if fn.body == nil {
		return
	}
	ast.Inspect(fn.body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			visit(n)
			return false
		}
		visit(n)
		return true
	})
}
func (a *analyzer) scan(fn *function) {
	walkBody(fn, func(n ast.Node) {
		if call, ok := n.(*ast.CallExpr); ok {
			if callee := a.resolve(fn, call.Fun); callee != nil {
				fn.calls = append(fn.calls, callee)
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == fn.src.testing && sel.Sel.Name == "Benchmark" {
					fn.errs = append(fn.errs, fmt.Errorf("testing.Benchmark is unsupported"))
				}
			}
		}
		id, ok := n.(*ast.Ident)
		if !ok || a.handles[id.Obj] == "" {
			return
		}
		fn.usesHandle = true
		switch parent := a.parents[id].(type) {
		case *ast.SelectorExpr:
			if parent.X != id {
				break
			}
			method := parent.Sel.Name
			call, direct := a.parents[parent].(*ast.CallExpr)
			if method == "N" {
				fn.timed = true
				return
			}
			if !direct || call.Fun != parent {
				fn.errs = append(fn.errs, fmt.Errorf("benchmark method value %s is unsupported", method))
				return
			}
			switch method {
			case "Run":
				if len(call.Args) != 2 || !a.callback(a.resolve(fn, call.Args[1])) {
					fn.errs = append(fn.errs, fmt.Errorf("unresolved b.Run callback"))
					return
				}
				fn.parent = true
				fn.children = append(fn.children, a.resolve(fn, call.Args[1]))
			case "RunParallel":
				fn.timed = true
				if len(call.Args) != 1 || a.resolve(fn, call.Args[0]) == nil {
					fn.errs = append(fn.errs, fmt.Errorf("unresolved b.RunParallel callback"))
					return
				}
				// Parallel workers do not create benchmark names. Analyze them
				// for hidden delegation, but the enclosing leaf receives the Skip.
				fn.calls = append(fn.calls, a.resolve(fn, call.Args[0]))
			case "Loop", "StartTimer", "ResetTimer", "StopTimer", "Elapsed", "ReportMetric":
				fn.timed = true
			case "Helper", "Fatal", "Fatalf", "Fail", "FailNow", "Error", "Errorf", "Log", "Logf", "Skip", "Skipf", "SkipNow", "Skipped", "Failed", "Name", "Cleanup", "TempDir", "Setenv", "Chdir", "Context", "Output", "SetBytes", "ReportAllocs", "SetParallelism":
			default:
				fn.errs = append(fn.errs, fmt.Errorf("unsupported benchmark method %s", method))
			}
			return
		case *ast.CallExpr:
			callee := a.resolve(fn, parent.Fun)
			for i, arg := range parent.Args {
				if arg == id && callee != nil && i < len(callee.params) && callee.handles[callee.params[i].Obj] != "" {
					return
				}
			}
		}
		fn.errs = append(fn.errs, fmt.Errorf("ambiguous benchmark handle use %s (aliases and unknown delegation are unsupported)", id.Name))
	})
}

func (a *analyzer) checkEscapes(fn *function) error {
	var found error
	walkBody(fn, func(n ast.Node) {
		if found != nil {
			return
		}
		var target *function
		switch n := n.(type) {
		case *ast.FuncLit:
			target = a.nodes[n]
		case *ast.Ident:
			target = a.resolve(fn, n)
		}
		if target == nil || (!target.usesHandle && len(target.handles) == 0) {
			return
		}
		parent := a.parents[n]
		switch p := parent.(type) {
		case *ast.CallExpr:
			if p.Fun == n {
				return
			}
			if sel, ok := p.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" && len(p.Args) == 2 && p.Args[1] == n {
				if id, ok := sel.X.(*ast.Ident); ok && a.handles[id.Obj] != "" {
					return
				}
			}
			if sel, ok := p.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "RunParallel" && len(p.Args) == 1 && p.Args[0] == n && !target.parent {
				if id, ok := sel.X.(*ast.Ident); ok && a.handles[id.Obj] != "" {
					return
				}
			}
		case *ast.AssignStmt:
			for i, rhs := range p.Rhs {
				if rhs == n && len(p.Rhs) == len(p.Lhs) {
					if id, ok := p.Lhs[i].(*ast.Ident); ok && a.bindings[id.Obj] == target && a.assigns[id.Obj] == 1 {
						return
					}
				}
			}
			// The declaration's identifier is a binding, not a function escape.
			for _, lhs := range p.Lhs {
				if lhs == n {
					return
				}
			}
		case *ast.ValueSpec:
			for i, rhs := range p.Values {
				if rhs == n && len(p.Values) == len(p.Names) && a.bindings[p.Names[i].Obj] == target && a.assigns[p.Names[i].Obj] == 1 {
					return
				}
			}
			for _, id := range p.Names {
				if id == n {
					return
				}
			}
		}
		found = fmt.Errorf("%s:%d (%s): benchmark closure escapes direct call/Run; unsupported dynamic delegation", fn.src.path, a.fset.Position(n.Pos()).Line, fn.name)
	})
	return found
}

// Names use Go's own b.Name normalization. JSONv2 includes all stdlib leaf
// variants, including stdlib-Valid, as well as the native-v2 family.
func selectRow(suite, name string) bool {
	if strings.Split(name, "/")[0] == "BenchmarkCPPPeer" && suite != "root" {
		return false
	}
	if suite != "jsonv2" {
		return true
	}
	if strings.HasPrefix(name, "BenchmarkJSONv2Native/") {
		return true
	}
	for _, part := range strings.Split(name, "/")[1:] {
		if part == "stdlib" || strings.HasPrefix(part, "stdlib-") {
			return true
		}
	}
	return false
}
