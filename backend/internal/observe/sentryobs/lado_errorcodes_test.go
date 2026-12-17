package sentryobs

// LADO fork: a wider scan than TestServerFaultCodesAreSafeForSentry, which
// reads string literals only. LADO services pass most codes as package
// constants or through a small wrapper (ladotask's completionInternal), and
// those codes reached Sentry untitled while the literal scan stayed green.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// ladoScanPackage is one directory of non-test Go files under backend/internal.
type ladoScanPackage struct {
	files     []*ast.File
	constants map[string]string // package-level const and var names bound to a string literal
}

// ladoWrapperKey names a function or method by its directory and name: a call
// with that name in the same directory is taken to be a call of it.
type ladoWrapperKey struct {
	dir  string
	name string
}

// ladoServerFaultCodes returns every code the source under fsys (rooted at
// backend/internal) passes as the code of a server-fault response, keyed to
// one place that uses it. A code may be a string literal, a package constant
// or variable of the same package, an imported package's constant (pkg.Name),
// or one of those passed to a function that hands its parameter straight on as
// the code. Runtime values (fields such as apiErr.Code, local variables) are
// not resolved.
func ladoServerFaultCodes(t *testing.T, fsys fs.FS, modulePath string) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	packages := map[string]*ladoScanPackage{}
	var dirs []string
	walkErr := fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := path.Dir(name)
		pkg := packages[dir]
		if pkg == nil {
			pkg = &ladoScanPackage{constants: map[string]string{}}
			packages[dir] = pkg
			dirs = append(dirs, dir)
		}
		pkg.files = append(pkg.files, file)
		return nil
	})
	if walkErr != nil {
		t.Fatalf("scan backend source: %v", walkErr)
	}
	sort.Strings(dirs)

	// (1) Package-level names bound to a string literal, grouped and typed
	// declarations included.
	for _, dir := range dirs {
		pkg := packages[dir]
		for _, file := range pkg.files {
			for _, decl := range file.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
					continue
				}
				for _, spec := range gen.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range value.Names {
						if i >= len(value.Values) {
							break
						}
						if text, ok := ladoStringLiteral(value.Values[i]); ok {
							pkg.constants[name.Name] = text
						}
					}
				}
			}
		}
	}

	internalPrefix := modulePath + "/internal/"
	importsOf := func(file *ast.File) map[string]string {
		imports := map[string]string{}
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil || !strings.HasPrefix(importPath, internalPrefix) {
				continue
			}
			name := path.Base(importPath)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = strings.TrimPrefix(importPath, internalPrefix)
		}
		return imports
	}

	// (2) The argument resolver.
	resolve := func(dir string, imports map[string]string, expr ast.Expr) (string, bool) {
		switch arg := expr.(type) {
		case *ast.BasicLit:
			return ladoStringLiteral(arg)
		case *ast.Ident:
			text, ok := packages[dir].constants[arg.Name]
			return text, ok
		case *ast.SelectorExpr:
			ident, ok := arg.X.(*ast.Ident)
			if !ok {
				return "", false
			}
			importDir, ok := imports[ident.Name]
			if !ok || packages[importDir] == nil {
				return "", false
			}
			text, ok := packages[importDir].constants[arg.Sel.Name]
			return text, ok
		}
		return "", false
	}

	// (4a) Functions and methods that pass one of their parameters on as the
	// code of a server-fault call.
	wrappers := map[ladoWrapperKey]map[int]struct{}{}
	for _, dir := range dirs {
		for _, file := range packages[dir].files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				params := map[string]int{}
				index := 0
				for _, field := range fn.Type.Params.List {
					if len(field.Names) == 0 {
						index++
						continue
					}
					for _, name := range field.Names {
						params[name.Name] = index
						index++
					}
				}
				ast.Inspect(fn.Body, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					codeIndex, ok := ladoServerFaultCodeIndex(call)
					if !ok || codeIndex >= len(call.Args) {
						return true
					}
					ident, ok := call.Args[codeIndex].(*ast.Ident)
					if !ok {
						return true
					}
					if param, ok := params[ident.Name]; ok {
						key := ladoWrapperKey{dir: dir, name: fn.Name.Name}
						if wrappers[key] == nil {
							wrappers[key] = map[int]struct{}{}
						}
						wrappers[key][param] = struct{}{}
					}
					return true
				})
			}
		}
	}

	// (3) and (4b) Resolve the code of every server-fault call and every
	// same-directory call of a wrapper.
	codes := map[string]string{}
	record := func(dir string, imports map[string]string, call *ast.CallExpr, index int) {
		if index >= len(call.Args) {
			return
		}
		code, ok := resolve(dir, imports, call.Args[index])
		if !ok || code == "" {
			return
		}
		if _, seen := codes[code]; !seen {
			codes[code] = fset.Position(call.Pos()).String()
		}
	}
	for _, dir := range dirs {
		for _, file := range packages[dir].files {
			imports := importsOf(file)
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if index, ok := ladoServerFaultCodeIndex(call); ok {
					record(dir, imports, call, index)
					return true
				}
				var name string
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					name = fun.Name
				case *ast.SelectorExpr:
					if ident, ok := fun.X.(*ast.Ident); ok {
						if _, imported := imports[ident.Name]; imported {
							return true
						}
					}
					name = fun.Sel.Name
				default:
					return true
				}
				for index := range wrappers[ladoWrapperKey{dir: dir, name: name}] {
					record(dir, imports, call, index)
				}
				return true
			})
		}
	}
	return codes
}

// ladoServerFaultCodeIndex reports which argument of call carries the code of
// a server-fault response; the calls are those serverFaultCodesInSource reads.
func ladoServerFaultCodeIndex(call *ast.CallExpr) (int, bool) {
	selector := func(expr ast.Expr) (pkg, name string) {
		sel, ok := expr.(*ast.SelectorExpr)
		if !ok {
			return "", ""
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok {
			return "", ""
		}
		return ident.Name, sel.Sel.Name
	}
	pkg, name := selector(call.Fun)
	switch {
	case pkg == "apierr" && (name == "Internal" || name == "InternalCause" || name == "NotImplemented"):
		return 0, true
	case pkg == "apierr" && name == "New" && len(call.Args) > 0:
		if kindPkg, kind := selector(call.Args[0]); kindPkg == "apierr" && (kind == "KindInternal" || kind == "KindNotImplemented") {
			return 1, true
		}
	case pkg == "envelope" && name == "WriteErrorWithCode":
		return 3, true
	case pkg == "envelope" && name == "WriteAPIError" && len(call.Args) > 2:
		if statusPkg, status := selector(call.Args[2]); statusPkg == "http" {
			if _, fault := serverFaultStatuses[status]; fault {
				return 4, true
			}
		}
	}
	return 0, false
}

func ladoStringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return text, true
}

// The scanner finds codes passed as constants, variables, imported constants
// and through a wrapper, and leaves runtime values alone.
func TestLadoServerFaultScanResolvesConstantsAndWrappers(t *testing.T) {
	fsys := fstest.MapFS{
		"service/a/codes.go": {Data: []byte(`package a

type Code string

const (
	CodeConst            = "A_CONST_FAILED"
	CodeTyped       Code = "A_TYPED_FAILED"
	CodeWrapped          = "A_WRAPPED_METHOD_FAILED"
	CodeNotUsed          = "A_NOT_USED"
)

var codeVar = "A_VAR_FAILED"
`)},
		"service/a/a.go": {Data: []byte(`package a

import (
	"example.com/m/internal/apierr"
	"example.com/m/internal/service/b"
	bb "example.com/m/internal/service/b"
	"example.com/m/internal/httpd/envelope"
)

type Service struct{}

func (s *Service) work(apiErr *apierr.Error) error {
	_ = apierr.Internal(CodeConst, "x")
	_ = apierr.InternalCause(codeVar, "x", nil)
	_ = apierr.New(apierr.KindInternal, string(CodeTyped), "x")
	_ = apierr.New(apierr.KindInternal, CodeTyped, "x")
	_ = apierr.NotImplemented(b.CodeB, "x")
	envelope.WriteErrorWithCode(nil, nil, 500, bb.CodeAlias, "x")
	_ = apierr.Internal(apiErr.Code, "runtime field")
	local := "A_LOCAL_RUNTIME"
	_ = apierr.Internal(local, "runtime local")
	_ = apierr.Internal("A_LITERAL_FAILED", "x")
	_ = apierr.New(apierr.KindNotFound, "A_NOT_FOUND", "x")
	return s.completionInternal("read", nil, CodeWrapped)
}

func (s *Service) completionInternal(what string, err error, code string) error {
	return apierr.Internal(code, "Failed to "+what)
}
`)},
		"service/a/a_test.go": {Data: []byte(`package a

import "example.com/m/internal/apierr"

var _ = apierr.Internal("A_TEST_ONLY", "x")
`)},
		"service/b/b.go": {Data: []byte(`package b

const (
	CodeB     = "B_IMPORTED_FAILED"
	CodeAlias = "B_ALIAS_FAILED"
)

func other() { writeConversationErrorWithCode(nil, nil, nil, "B_OTHER_DIR", "m") }
`)},
		"httpd/c/c.go": {Data: []byte(`package c

import (
	"net/http"

	"example.com/m/internal/httpd/envelope"
)

func writeConversationErrorWithCode(w http.ResponseWriter, r *http.Request, err error, fallbackCode, fallbackMessage string) {
	if fallbackCode == "" {
		fallbackCode = "C_DEFAULT_RUNTIME"
	}
	envelope.WriteAPIError(w, r, http.StatusInternalServerError, "internal", fallbackCode, fallbackMessage, nil)
}

func handle(w http.ResponseWriter, r *http.Request) {
	writeConversationErrorWithCode(w, r, nil, "C_WRAPPED_FUNC_FAILED", "m")
	writeConversationErrorWithCode(w, r, nil, "", "")
	envelope.WriteAPIError(w, r, http.StatusServiceUnavailable, "busy", "C_UNAVAILABLE", "m", nil)
	envelope.WriteAPIError(w, r, http.StatusBadRequest, "validation", "C_BAD_REQUEST", "m", nil)
	envelope.WriteAPIError(w, r, http.StatusBadGateway, "upstream", "C_BAD_GATEWAY", "m", nil)
}
`)},
	}
	codes := ladoServerFaultCodes(t, fsys, "example.com/m")
	var got []string
	for code := range codes {
		got = append(got, code)
	}
	sort.Strings(got)
	want := []string{
		"A_CONST_FAILED",
		"A_LITERAL_FAILED",
		"A_TYPED_FAILED",
		"A_VAR_FAILED",
		"A_WRAPPED_METHOD_FAILED",
		"B_ALIAS_FAILED",
		"B_IMPORTED_FAILED",
		"C_BAD_GATEWAY",
		"C_WRAPPED_FUNC_FAILED",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("codes = %v\nwant    %v", got, want)
	}
	if site := codes["A_WRAPPED_METHOD_FAILED"]; !strings.HasPrefix(site, "service/a/a.go:") {
		t.Fatalf("wrapped code site = %q, want the call in service/a/a.go", site)
	}
}

// Every server-fault code the daemon defines, however it is passed, must
// survive the Sentry scrubber, or its issue arrives as an untitled "HTTP
// server error". The codes are fixed identifiers in the source.
func TestLadoServerFaultCodesAreSafeForSentry(t *testing.T) {
	goMod, err := os.ReadFile("../../../go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	modulePath := ""
	for _, line := range strings.Split(string(goMod), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			modulePath = strings.TrimSpace(rest)
			break
		}
	}
	if modulePath == "" {
		t.Fatalf("go.mod names no module")
	}
	codes := ladoServerFaultCodes(t, os.DirFS("../.."), modulePath)
	if len(codes) < 40 {
		t.Fatalf("found only %d server-fault codes in source; the scan is broken", len(codes))
	}
	var missing []string
	for code, site := range codes {
		if !safeErrorCode(code) {
			missing = append(missing, code+" (backend/internal/"+site+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("add these server-fault codes to ladoSafeErrorCodes in lado_safe_error_codes.go:\n  %s", strings.Join(missing, "\n  "))
	}
}
