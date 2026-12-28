package lang

import (
	"bufio"
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

type GoImportEdge struct {
	FromFile   string
	ImportPath string
	TargetDir  string
}

type GoResult struct {
	FileCount         int
	ProdLOC           int
	TestLOC           int
	CmdBins           map[string]int
	DirLOC            map[string]int
	FileLOC           map[string]int
	ProdPkgs          map[string]string // pkgPath -> relDir
	MainPkgs          map[string]bool
	ImportsGraph      map[string]map[string]bool
	TestImports       map[string]bool
	Types             map[string]*GoType
	Delegates         map[string]map[string]bool // pkgPath.A -> set of B
	ImportEdges       []GoImportEdge
	QualityFindings   []model.QualityFinding
	FuncMetrics       []model.FuncMetric
	CloneBlocks       []GoCloneBlock
	FileImportWeights map[string]int
	FileInboundRefs   map[string]int
	PkgFileGraph      map[string]map[string][]string
	PkgFileDecls      map[string]map[string]int
}

type goParsedFile struct {
	relPath string
	relDir  string
	pkgPath string
	pkgName string
	isTest  bool
	fset    *token.FileSet
	ast     *ast.File
	imports []string
}

type GoType struct {
	Pkg        string
	Dir        string
	Name       string
	IsMain     bool
	DefFile    string
	Files      map[string]bool
	Methods    map[string]bool
	FieldTypes map[string]bool
	LOC        int
	ProdRefs   int
	TestRefs   int
	IsConcrete bool
}

func parseGoMod(data []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "module ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return strings.Trim(fields[1], `"`)
			}
		}
	}
	return ""
}

func recvTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return recvTypeName(t.X)
	case *ast.IndexExpr:
		return recvTypeName(t.X)
	case *ast.IndexListExpr:
		return recvTypeName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

func collectIdentNames(expr ast.Expr, out map[string]bool) {
	ast.Inspect(expr, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			out[id.Name] = true
		}
		return true
	})
}

func ExtractGo(files []model.SourceFile) GoResult {
	mods := map[string]string{}
	for _, f := range files {
		if path.Base(f.Path) == "go.mod" {
			if m := parseGoMod(f.Data); m != "" {
				dir := path.Dir(f.Path)
				if dir == "." {
					dir = ""
				}
				mods[dir] = m
			}
		}
	}
	resolvePkg := func(filePath string) (importPath, relDir string) {
		dir := path.Dir(filePath)
		if dir == "." {
			dir = ""
		}
		bestDir, bestMod := "", ""
		for md, mp := range mods {
			if md == "" || dir == md || strings.HasPrefix(dir, md+"/") {
				if bestMod == "" || len(md) > len(bestDir) {
					bestDir, bestMod = md, mp
				}
			}
		}
		if bestMod == "" {
			return dir, dir
		}
		sub := strings.TrimPrefix(strings.TrimPrefix(dir, bestDir), "/")
		if sub == "" {
			return bestMod, dir
		}
		return bestMod + "/" + sub, dir
	}

	res := GoResult{
		CmdBins:      map[string]int{},
		DirLOC:       map[string]int{},
		FileLOC:      map[string]int{},
		ProdPkgs:     map[string]string{},
		MainPkgs:     map[string]bool{},
		ImportsGraph: map[string]map[string]bool{},
		TestImports:  map[string]bool{},
		Types:        map[string]*GoType{},
		Delegates:    map[string]map[string]bool{},
	}

	getType := func(pkgPath, relDir, name string, isMain bool) *GoType {
		key := pkgPath + "." + name
		ts, ok := res.Types[key]
		if !ok {
			ts = &GoType{
				Pkg:        pkgPath,
				Dir:        relDir,
				Name:       name,
				IsMain:     isMain,
				Files:      map[string]bool{},
				Methods:    map[string]bool{},
				FieldTypes: map[string]bool{},
			}
			res.Types[key] = ts
		}
		return ts
	}

	var parsed []goParsedFile
	factoryToType := map[string]map[string]string{}

	for _, sf := range files {
		if !strings.HasSuffix(sf.Path, ".go") || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		res.FileCount++
		isTest := source.IsTestFile(sf.Path)
		lines := source.CountLines(sf.Data)
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, sf.Path, sf.Data, 0)
		if err != nil {
			continue
		}
		pkgPath, relDir := resolvePkg(sf.Path)
		var imps []string
		for _, imp := range af.Imports {
			v := strings.Trim(imp.Path.Value, `"`)
			imps = append(imps, v)
			if isTest {
				res.TestImports[v] = true
			}
		}
		parsed = append(parsed, goParsedFile{
			relPath: sf.Path,
			relDir:  relDir,
			pkgPath: pkgPath,
			pkgName: af.Name.Name,
			isTest:  isTest,
			fset:    fset,
			ast:     af,
			imports: imps,
		})

		if isTest {
			res.TestLOC += lines
			continue
		}
		res.ProdLOC += lines
		res.DirLOC[relDir] += lines
		res.FileLOC[sf.Path] = lines

		isMain := af.Name.Name == "main"
		if isMain {
			res.MainPkgs[pkgPath] = true
			if relDir == "cmd" || strings.HasPrefix(relDir, "cmd/") || strings.Contains(relDir, "/cmd/") {
				res.CmdBins[relDir] += lines
			}
		}
		res.ProdPkgs[pkgPath] = relDir
		if res.ImportsGraph[pkgPath] == nil {
			res.ImportsGraph[pkgPath] = map[string]bool{}
		}
		for _, imp := range imps {
			res.ImportsGraph[pkgPath][imp] = true
		}

		for _, decl := range af.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					tspec := spec.(*ast.TypeSpec)
					if _, isIface := tspec.Type.(*ast.InterfaceType); isIface {
						continue
					}
					ts := getType(pkgPath, relDir, tspec.Name.Name, isMain)
					ts.IsConcrete = true
					ts.DefFile = sf.Path
					ts.Files[sf.Path] = true
					start := fset.Position(tspec.Pos()).Line
					end := fset.Position(tspec.End()).Line
					ts.LOC += (end - start + 1)
					if st, ok := tspec.Type.(*ast.StructType); ok && st.Fields != nil {
						for _, field := range st.Fields.List {
							collectIdentNames(field.Type, ts.FieldTypes)
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) > 0 {
					tname := recvTypeName(d.Recv.List[0].Type)
					if tname != "" {
						ts := getType(pkgPath, relDir, tname, isMain)
						ts.IsConcrete = true
						ts.Methods[d.Name.Name] = true
						ts.Files[sf.Path] = true
						start := fset.Position(d.Pos()).Line
						end := fset.Position(d.End()).Line
						ts.LOC += (end - start + 1)
					}
				} else if d.Type.Results != nil {
					for _, r := range d.Type.Results.List {
						if rn := recvTypeName(r.Type); rn != "" {
							if factoryToType[pkgPath] == nil {
								factoryToType[pkgPath] = map[string]string{}
							}
							factoryToType[pkgPath][d.Name.Name] = rn
							break
						}
					}
				}
			}
		}
	}

	addDelegate := func(pkg, from, to string) {
		if from == "" || to == "" || from == to {
			return
		}
		k := pkg + "." + from
		if res.Delegates[k] == nil {
			res.Delegates[k] = map[string]bool{}
		}
		res.Delegates[k][to] = true
	}

	for _, ts := range res.Types {
		for ft := range ts.FieldTypes {
			if _, ok := res.Types[ts.Pkg+"."+ft]; ok {
				addDelegate(ts.Pkg, ts.Name, ft)
			}
		}
	}

	for _, pf := range parsed {
		if !pf.isTest {
			for _, imp := range pf.imports {
				targetDir := res.ProdPkgs[imp]
				res.ImportEdges = append(res.ImportEdges, GoImportEdge{
					FromFile:   pf.relPath,
					ImportPath: imp,
					TargetDir:  targetDir,
				})
			}
		}

		aliasToPkg := map[string]string{}
		for _, imp := range pf.ast.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if _, ok := res.ProdPkgs[p]; !ok {
				continue
			}
			alias := path.Base(p)
			if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
				alias = imp.Name.Name
			}
			aliasToPkg[alias] = p
		}

		ast.Inspect(pf.ast, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			targetPkg, ok := aliasToPkg[id.Name]
			if !ok {
				return true
			}
			sym := sel.Sel.Name
			tname := sym
			if mapped, ok := factoryToType[targetPkg][sym]; ok {
				tname = mapped
			} else if strings.HasPrefix(sym, "New") {
				tname = strings.TrimPrefix(sym, "New")
			}
			if ts, ok := res.Types[targetPkg+"."+tname]; ok {
				if pf.isTest {
					ts.TestRefs++
				} else {
					ts.ProdRefs++
				}
			}
			return true
		})

		targetPkg := pf.pkgPath
		if pf.isTest {
			if !strings.HasSuffix(pf.pkgName, "_test") {
				ast.Inspect(pf.ast, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					tname := id.Name
					if mapped, ok := factoryToType[targetPkg][id.Name]; ok {
						tname = mapped
					}
					if ts, ok := res.Types[targetPkg+"."+tname]; ok {
						ts.TestRefs++
					}
					return true
				})
			}
		} else {
			for _, decl := range pf.ast.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				ownType := ""
				if fd.Recv != nil && len(fd.Recv.List) > 0 {
					ownType = recvTypeName(fd.Recv.List[0].Type)
				} else if mapped, ok := factoryToType[targetPkg][fd.Name.Name]; ok {
					ownType = mapped
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					tname := id.Name
					if mapped, ok := factoryToType[targetPkg][id.Name]; ok {
						tname = mapped
					}
					if tname == ownType {
						return true
					}
					if ts, ok := res.Types[targetPkg+"."+tname]; ok {
						ts.ProdRefs++
						if ownType != "" {
							addDelegate(targetPkg, ownType, tname)
						}
					}
					return true
				})
			}
		}
	}

	extractGoQuality(parsed, &res)
	extractGoClones(parsed, &res)
	extractGoCoupling(parsed, &res)
	return res
}
