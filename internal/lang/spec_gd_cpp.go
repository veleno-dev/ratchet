package lang

import (
	"path"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/veleno-dev/ratchet/internal/model"
)

var gdLifecycleHooks = map[string]bool{
	"_init": true, "_ready": true, "_process": true, "_physics_process": true,
	"_input": true, "_unhandled_input": true, "_unhandled_key_input": true,
	"_enter_tree": true, "_exit_tree": true, "_draw": true, "_notification": true,
}

func gdSpec() TreeSpec {
	return TreeSpec{
		Lang:         model.LangGD,
		Grammar:      func(string) string { return "gdscript" },
		IdentTypes:   map[string]bool{"identifier": true, "name": true},
		StringTypes:  map[string]bool{"string": true},
		NumberTypes:  map[string]bool{"integer": true, "float": true},
		CommentTypes: map[string]bool{"comment": true},
		ExtractFile:  extractGDFile,
	}
}

func extractGDFile(ctx *TreeContext, fact *model.FileFact) []TreeFunc {
	typeName := strings.TrimSuffix(path.Base(ctx.File.Path), path.Ext(ctx.File.Path))
	methodSet := map[string]bool{}
	var methods []string
	root := ctx.Tree.RootNode()
	for i := 0; i < root.NamedChildCount(); i++ {
		child := root.NamedChild(i)
		switch ctx.Type(child) {
		case "class_name_statement":
			if name := firstChildTextByType(ctx, child, "name"); name != "" {
				typeName = name
			}
		case "function_definition":
			name := firstChildTextByType(ctx, child, "name")
			if name != "" && !methodSet[name] {
				methodSet[name] = true
				if !gdLifecycleHooks[name] {
					methods = append(methods, name)
				}
			}
		}
	}
	fact.Types = []model.TypeFact{{
		Pkg:      ctx.Dir,
		Dir:      ctx.Dir,
		Name:     typeName,
		Lang:     model.LangGD,
		DefFile:  ctx.File.Path,
		Files:    []string{ctx.File.Path},
		LOC:      fact.LOC,
		Methods:  methods,
		BodyRefs: collectSubtreeIdents(ctx, root, typeName),
	}}
	return nil
}

func firstChildTextByType(ctx *TreeContext, n *gotreesitter.Node, target string) string {
	for i := 0; i < n.NamedChildCount(); i++ {
		if ch := n.NamedChild(i); ctx.Type(ch) == target {
			return ctx.Text(ch)
		}
	}
	return ""
}

func cppSpec() TreeSpec {
	return TreeSpec{
		Lang:         model.LangCPP,
		Grammar:      func(string) string { return "cpp" },
		IdentTypes:   map[string]bool{"identifier": true, "field_identifier": true, "type_identifier": true},
		StringTypes:  map[string]bool{"string_literal": true, "raw_string_literal": true},
		NumberTypes:  map[string]bool{"number_literal": true},
		CommentTypes: map[string]bool{"comment": true},
	}
}
