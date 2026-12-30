package lang

import (
	"fmt"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

const (
	pyNestedDefMinLOC = 8
)

func extractPyQuality(sf model.SourceFile, mod pyModule, cfg config.Config) []model.QualityFinding {
	var findings []model.QualityFinding
	findings = append(findings, ScanSuppressMarkers(sf.Path, model.LangPy, sf.Data)...)
	findings = append(findings, checkPyFuncRules(mod)...)
	findings = append(findings, checkPyStmtRules(mod)...)
	findings = append(findings, checkPyExceptRules(mod)...)
	findings = append(findings, checkPyTopLevelSprawl(mod, cfg.Quality.MaxPyTopLevel)...)
	return findings
}

func checkPyFuncRules(mod pyModule) []model.QualityFinding {
	var findings []model.QualityFinding
	scope := fileDir(mod.filePath)
	for _, fn := range mod.funcs {
		if finding, ok := vowellessFinding(mod.filePath, scope, fn.name, fn.startLine); ok {
			findings = append(findings, finding)
		}
		if fn.parentIdx >= 0 && fn.endLine-fn.startLine+1 >= pyNestedDefMinLOC {
			findings = append(findings, mod.finding(
				"py-nested-def",
				fn.qualName(),
				fn.startLine,
				fmt.Sprintf("%s:%d: nested def %s spans %d LOC", mod.filePath, fn.startLine, fn.name, fn.endLine-fn.startLine+1),
				"Extract the nested function to module level or a class method.",
			))
		}
		if fn.nestedCount > 1 {
			findings = append(findings, mod.finding(
				"py-nested-def",
				fn.qualName()+":multi",
				fn.startLine,
				fmt.Sprintf("%s:%d: function %s declares %d nested defs", mod.filePath, fn.startLine, fn.name, fn.nestedCount),
				"Extract nested helper functions to module level.",
			))
		}
		if fn.hasVarArgs && fn.hasKwArgs && !fn.isDecorator && !inDecoratorFunc(mod.funcs, fn.startLine) {
			findings = append(findings, mod.finding(
				"py-kwargs-soup",
				fn.qualName()+":passthrough",
				fn.startLine,
				fmt.Sprintf("%s:%d: function %s accepts untyped *args and **kwargs passthrough", mod.filePath, fn.startLine, fn.name),
				"Replace *args/**kwargs with explicit parameters or a typed dataclass.",
			))
		}
		findings = append(findings, checkPyInlineImports(mod, fn)...)
	}
	return findings
}

func checkPyInlineImports(mod pyModule, fn pyFunc) []model.QualityFinding {
	var findings []model.QualityFinding
	for _, stmt := range fn.stmts {
		if isPyImportLine(stmt.text) {
			findings = append(findings, mod.finding(
				"py-inline-import",
				fn.qualName()+":inline-import",
				stmt.line,
				fmt.Sprintf("%s:%d: inline import inside %s", mod.filePath, stmt.line, fn.name),
				"Move imports to the top of the module.",
			))
		}
	}
	return findings
}

func isPyImportLine(text string) bool {
	if strings.HasPrefix(text, "import ") {
		return true
	}
	return strings.HasPrefix(text, "from ") && strings.Contains(text, " import ")
}

func checkPyStmtRules(mod pyModule) []model.QualityFinding {
	var findings []model.QualityFinding
	for _, stmt := range mod.stmts {
		if hasSemicolonPackedStmt(stmt.text) {
			findings = append(findings, mod.finding(
				"code-golf",
				"semicolon",
				stmt.line,
				fmt.Sprintf("%s:%d: semicolon-packed statements on one line", mod.filePath, stmt.line),
				"Split each statement onto its own line.",
			))
		}
		if hasNestedInlineTernary(stmt.text) {
			findings = append(findings, mod.finding(
				"code-golf",
				"ternary",
				stmt.line,
				fmt.Sprintf("%s:%d: nested inline ternary expression", mod.filePath, stmt.line),
				"Replace nested ternary with an if/elif/else block or lookup map.",
			))
		}
		if isPyMonkeyPatch(stmt.text) {
			findings = append(findings, mod.finding(
				"py-monkey-patch",
				"monkey",
				stmt.line,
				fmt.Sprintf("%s:%d: runtime monkey-patch of private attribute or MethodType", mod.filePath, stmt.line),
				"Use a public method or subclass instead of patching private attributes at runtime.",
			))
		}
		if !isPyDefStart(stmt.text) && !inDecoratorFunc(mod.funcs, stmt.line) && hasKwargsUnpacking(stmt.text) {
			findings = append(findings, mod.finding(
				"py-kwargs-soup",
				"unpack",
				stmt.line,
				fmt.Sprintf("%s:%d: **kwargs dictionary unpacking", mod.filePath, stmt.line),
				"Pass explicit named arguments instead of unpacking a kwargs dict.",
			))
		}
	}
	return findings
}

func inDecoratorFunc(funcs []pyFunc, line int) bool {
	for _, fn := range funcs {
		if fn.isDecorator && line >= fn.startLine && line <= fn.endLine {
			return true
		}
	}
	return false
}

func isDecoratorName(name string) bool {
	lower := strings.ToLower(name)
	return lower == "wrapper" || lower == "decorator" || strings.HasSuffix(lower, "_decorator")
}

func isDecoratorBodyHint(trimmed string) bool {
	return strings.Contains(trimmed, "wraps(") || strings.Contains(trimmed, "functools.wraps")
}

func markDecoratorFuncs(funcs []pyFunc) {
	for i := range funcs {
		if funcs[i].parentIdx >= 0 && funcs[i].isDecorator {
			funcs[funcs[i].parentIdx].isDecorator = true
		}
	}
	for i := range funcs {
		if funcs[i].parentIdx >= 0 && funcs[funcs[i].parentIdx].isDecorator {
			funcs[i].isDecorator = true
		}
	}
}

func hasSemicolonPackedStmt(text string) bool {
	idx := strings.IndexByte(text, ';')
	if idx < 0 {
		return false
	}
	before := strings.TrimSpace(text[:idx])
	after := strings.TrimSpace(text[idx+1:])
	return before != "" && after != ""
}

func hasNestedInlineTernary(text string) bool {
	if strings.HasPrefix(text, "if ") || strings.HasPrefix(text, "elif ") {
		return false
	}
	for _, part := range splitTopLevelCommas(text) {
		if ifCount, elseCount := countTernaryKeywords(part); ifCount >= 2 && elseCount >= 2 {
			return true
		}
	}
	return false
}

func countBoolOps(text string) int {
	count := 0
	lastOp := ""
	for _, ident := range extractIdents(text) {
		if ident != "and" && ident != "or" {
			continue
		}
		if ident != lastOp {
			count++
			lastOp = ident
		}
	}
	return count
}

func countTernaryKeywords(text string) (ifCount, elseCount int) {
	for _, ident := range extractIdents(text) {
		if ident == "if" {
			ifCount++
		} else if ident == "else" {
			elseCount++
		}
	}
	return ifCount, elseCount
}

func isPyMonkeyPatch(text string) bool {
	if strings.Contains(text, "MethodType(") {
		return true
	}
	search := text
	for {
		dotIdx := strings.Index(search, "._")
		if dotIdx < 0 {
			return false
		}
		recv := trailingIdent(search[:dotIdx])
		rest := search[dotIdx+2:]
		name := leadingIdent(rest)
		if name != "" && recv != "" && recv != "self" && recv != "cls" && !strings.HasPrefix(name, "_") {
			after := strings.TrimSpace(rest[len(name):])
			if isSingleAssignPrefix(after) {
				return true
			}
		}
		search = search[dotIdx+2:]
	}
}

func trailingIdent(text string) string {
	end := len(text)
	for end > 0 && (isIdentChar(text[end-1]) || (text[end-1] >= '0' && text[end-1] <= '9')) {
		end--
	}
	return text[end:]
}

func isSingleAssignPrefix(after string) bool {
	return strings.HasPrefix(after, "=") && !strings.HasPrefix(after, "==")
}

func hasKwargsUnpacking(text string) bool {
	search := text
	for {
		idx := strings.Index(search, "**")
		if idx < 0 {
			return false
		}
		rest := search[idx+2:]
		name := leadingIdent(rest)
		if name != "" && strings.Contains(strings.ToLower(name), "kwargs") {
			return true
		}
		search = rest
	}
}

func checkPyExceptRules(mod pyModule) []model.QualityFinding {
	var findings []model.QualityFinding
	for i, stmt := range mod.stmts {
		if !isPyExceptLine(stmt.text) {
			continue
		}
		body := collectBlockBody(mod.stmts, i)
		if isSilentPyExcept(stmt.text, body) {
			findings = append(findings, mod.finding(
				"silent-catch",
				"except",
				stmt.line,
				fmt.Sprintf("%s:%d: except handler silently discards error", mod.filePath, stmt.line),
				"Handle, log, or re-raise the exception instead of ignoring it.",
			))
		}
		if isBroadPyExcept(stmt.text) && !exceptBodyRaises(stmt.text, body) {
			findings = append(findings, mod.finding(
				"py-broad-except",
				"broad",
				stmt.line,
				fmt.Sprintf("%s:%d: broad except handler without raise", mod.filePath, stmt.line),
				"Catch a specific exception type or re-raise after handling.",
			))
		}
	}
	return findings
}

func isPyExceptLine(text string) bool {
	return strings.HasPrefix(text, "except:") || strings.HasPrefix(text, "except ")
}

func collectBlockBody(stmts []pyStmt, headerIdx int) []pyStmt {
	headerIndent := stmts[headerIdx].indent
	var body []pyStmt
	for i := headerIdx + 1; i < len(stmts); i++ {
		if stmts[i].indent <= headerIndent {
			break
		}
		body = append(body, stmts[i])
	}
	return body
}

func inlineExceptBody(header string) string {
	idx := strings.IndexByte(header, ':')
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(header[idx+1:])
}

func isSilentPyExcept(header string, body []pyStmt) bool {
	if inline := inlineExceptBody(header); inline != "" {
		return isNoopStmt(inline)
	}
	return len(body) == 1 && isNoopStmt(body[0].text)
}

func isNoopStmt(text string) bool {
	return text == "pass" || text == "..." || text == "continue"
}

func isBroadPyExcept(header string) bool {
	trimmed := strings.TrimSpace(strings.TrimPrefix(header, "except"))
	if strings.HasPrefix(trimmed, ":") {
		return true
	}
	for _, ident := range extractIdents(header) {
		if ident == "Exception" || ident == "BaseException" {
			return true
		}
	}
	return false
}

func exceptBodyRaises(header string, body []pyStmt) bool {
	if inline := inlineExceptBody(header); inline != "" {
		return strings.HasPrefix(inline, "raise")
	}
	for _, stmt := range body {
		if stmt.text == "raise" || strings.HasPrefix(stmt.text, "raise ") {
			return true
		}
	}
	return false
}

func checkPyTopLevelSprawl(mod pyModule, maxTopLevel int) []model.QualityFinding {
	if maxTopLevel <= 0 {
		return nil
	}
	count := countPyTopLevelExec(mod.stmts)
	if count <= maxTopLevel {
		return nil
	}
	return []model.QualityFinding{
		mod.finding(
			"py-top-level-sprawl",
			"top-level",
			1,
			fmt.Sprintf("%s: %d executable top-level statements (max %d)", mod.filePath, count, maxTopLevel),
			"Move executable script logic into main() under if __name__ == '__main__':.",
		),
	}
}

func countPyTopLevelExec(stmts []pyStmt) int {
	count := 0
	for _, stmt := range stmts {
		if stmt.indent != 0 {
			continue
		}
		if isTopLevelDeclaration(stmt.text) {
			continue
		}
		count++
	}
	return count
}

func isTopLevelDeclaration(text string) bool {
	return isPyDefStart(text) ||
		strings.HasPrefix(text, "class ") ||
		isPyImportLine(text) ||
		strings.HasPrefix(text, "@") ||
		strings.HasPrefix(text, "if __name__")
}

func (m pyModule) finding(rule, keySuffix string, line int, message, fix string) model.QualityFinding {
	key := m.filePath + ":" + keySuffix
	return model.QualityFinding{
		Rule:    rule,
		Key:     key,
		Target:  key,
		File:    m.filePath,
		Line:    line,
		Message: message,
		Fix:     fix,
	}
}
