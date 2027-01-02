package lang

import (
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

type Result struct {
	Lang            model.Lang
	Files           []model.FileFact
	Funcs           []model.FuncMetric
	cloneBlocks     []cloneBlock
	QualityFindings []model.QualityFinding
	Go              *GoResult
}

type Analyzer interface {
	Lang() model.Lang
	Analyze(files []model.SourceFile, cfg config.Config) Result
}

func Analyzers() []Analyzer {
	return []Analyzer{
		goAnalyzer{},
		newTreeAnalyzer(tsSpec()),
		newTreeAnalyzer(pySpec()),
		newTreeAnalyzer(gdSpec()),
		newTreeAnalyzer(cppSpec()),
	}
}

// ContractAnalyzers returns the languages required to cover every universal contract rule in rules.yaml.
func ContractAnalyzers() []Analyzer {
	return []Analyzer{
		goAnalyzer{},
		newTreeAnalyzer(tsSpec()),
		newTreeAnalyzer(pySpec()),
	}
}

type goAnalyzer struct{}

func (goAnalyzer) Lang() model.Lang { return model.LangGo }

func (goAnalyzer) Analyze(files []model.SourceFile, _ config.Config) Result {
	res := ExtractGo(files)
	return Result{
		Lang:            model.LangGo,
		Funcs:           res.FuncMetrics,
		cloneBlocks:     res.cloneBlocks,
		QualityFindings: res.QualityFindings,
		Go:              &res,
	}
}
