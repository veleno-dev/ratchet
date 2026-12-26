package lang

import (
	"path"
	"strings"
	"unicode"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

func ExtractGD(files []model.SourceFile) []model.FileFact {
	var out []model.FileFact
	for _, sf := range files {
		l, ok := source.DetectLang(sf.Path)
		if !ok || l != model.LangGD || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		out = append(out, parseGDFile(sf))
	}
	return out
}

func ExtractCPP(files []model.SourceFile) []model.FileFact {
	var out []model.FileFact
	for _, sf := range files {
		l, ok := source.DetectLang(sf.Path)
		if !ok || l != model.LangCPP || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		dir := fileDir(sf.Path)
		out = append(out, model.FileFact{
			Path:   sf.Path,
			Dir:    dir,
			Pkg:    dir,
			Lang:   model.LangCPP,
			IsTest: source.IsTestFile(sf.Path),
			LOC:    source.CountLines(sf.Data),
		})
	}
	return out
}

func fileDir(p string) string {
	dir := path.Dir(p)
	if dir == "." {
		return ""
	}
	return dir
}

var gdLifecycleHooks = map[string]bool{
	"_init": true, "_ready": true, "_process": true, "_physics_process": true,
	"_input": true, "_unhandled_input": true, "_unhandled_key_input": true,
	"_enter_tree": true, "_exit_tree": true, "_draw": true, "_notification": true,
}

func parseGDFile(sf model.SourceFile) model.FileFact {
	dir := fileDir(sf.Path)
	ff := model.FileFact{
		Path:      sf.Path,
		Dir:       dir,
		Pkg:       dir,
		Lang:      model.LangGD,
		IsTest:    source.IsTestFile(sf.Path),
		LOC:       source.CountLines(sf.Data),
		IdentRefs: map[string]int{},
	}

	typeName := strings.TrimSuffix(path.Base(sf.Path), path.Ext(sf.Path))
	var methods []string
	seen := map[string]bool{}
	bodyRefSet := map[string]bool{}

	for _, line := range stripPyStringsAndComments(string(sf.Data)) {
		line = strings.TrimRight(line, "\r")
		for _, id := range extractIdents(line) {
			ff.IdentRefs[id]++
			bodyRefSet[id] = true
		}
		if strings.HasPrefix(line, "class_name ") {
			if name := leadingIdent(line[len("class_name "):]); name != "" {
				typeName = name
			}
			continue
		}
		var rest string
		switch {
		case strings.HasPrefix(line, "func "):
			rest = line[len("func "):]
		case strings.HasPrefix(line, "static func "):
			rest = line[len("static func "):]
		default:
			continue
		}
		rest = strings.TrimSpace(rest)
		name := leadingIdent(rest)
		if name == "" || seen[name] {
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(rest[len(name):], " \t"), "(") {
			seen[name] = true
			if !gdLifecycleHooks[name] {
				methods = append(methods, name)
			}
		}
	}

	delete(bodyRefSet, typeName)
	bodyRefs := make([]string, 0, len(bodyRefSet))
	for id := range bodyRefSet {
		bodyRefs = append(bodyRefs, id)
	}

	ff.Types = []model.TypeFact{{
		Pkg:      dir,
		Dir:      dir,
		Name:     typeName,
		Lang:     model.LangGD,
		DefFile:  sf.Path,
		Files:    []string{sf.Path},
		LOC:      ff.LOC,
		Methods:  methods,
		BodyRefs: bodyRefs,
	}}
	return ff
}

func leadingIdent(s string) string {
	s = strings.TrimLeft(s, " \t")
	i := 0
	for i < len(s) {
		r := rune(s[i])
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return ""
			}
		} else if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		i++
	}
	return s[:i]
}
