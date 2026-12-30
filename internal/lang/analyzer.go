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
		tsAnalyzer{},
		pyAnalyzer{},
		gdAnalyzer{},
		cppAnalyzer{},
	}
}

// ContractAnalyzers returns the languages required to cover every universal contract rule in rules.yaml.
func ContractAnalyzers() []Analyzer {
	return []Analyzer{
		goAnalyzer{},
		tsAnalyzer{},
		pyAnalyzer{},
	}
}

type goAnalyzer struct{}

func (goAnalyzer) Lang() model.Lang { return model.LangGo }

func (goAnalyzer) Analyze(files []model.SourceFile, cfg config.Config) Result {
	res := ExtractGo(files)
	return Result{
		Lang:            model.LangGo,
		Funcs:           res.FuncMetrics,
		cloneBlocks:     res.cloneBlocks,
		QualityFindings: res.QualityFindings,
		Go:              &res,
	}
}

type tsAnalyzer struct{}

func (tsAnalyzer) Lang() model.Lang { return model.LangTS }

func (tsAnalyzer) Analyze(files []model.SourceFile, cfg config.Config) Result {
	return extractTSResult(files, cfg)
}

type pyAnalyzer struct{}

func (pyAnalyzer) Lang() model.Lang { return model.LangPy }

func (pyAnalyzer) Analyze(files []model.SourceFile, cfg config.Config) Result {
	return extractPyResult(files, cfg)
}

type gdAnalyzer struct{}

func (gdAnalyzer) Lang() model.Lang { return model.LangGD }

func (gdAnalyzer) Analyze(files []model.SourceFile, _ config.Config) Result {
	return Result{Lang: model.LangGD, Files: ExtractGD(files)}
}

type cppAnalyzer struct{}

func (cppAnalyzer) Lang() model.Lang { return model.LangCPP }

func (cppAnalyzer) Analyze(files []model.SourceFile, _ config.Config) Result {
	return Result{Lang: model.LangCPP, Files: ExtractCPP(files)}
}
