package config

import (
	"fmt"
	"strconv"
)

func parseQualityLine(quality *Quality, trimmed string, lineNo int) error {
	key, val, ok := splitKV(trimmed)
	if !ok {
		return fmt.Errorf("line %d: expected key: value under quality", lineNo)
	}
	value := unquote(val)
	switch key {
	case "mode":
		quality.Mode = value
	case "forbidden_suffix":
		quality.ForbiddenSuffix = value
	case "test_name":
		quality.TestName = value
	case "telescoping_wrapper":
		quality.TelescopingWrapper = value
	case "file_hygiene":
		quality.FileHygiene = value
	case "code_golf":
		quality.CodeGolf = value
	case "func_complexity":
		quality.FuncComplexity = value
	case "func_params":
		quality.FuncParams = value
	case "func_tail":
		quality.FuncTail = value
	case "max_test_chars", "max_test_words", "max_test_run_words", "max_cognitive", "max_params", "new_func_loc", "tail_min_funcs":
		num, err := strconv.Atoi(value)
		if err != nil || num < 0 {
			return fmt.Errorf("line %d: invalid integer %q for quality.%s", lineNo, val, key)
		}
		setQualityThreshold(quality, key, num)
	default:
		return fmt.Errorf("line %d: unknown quality field %q", lineNo, key)
	}
	return nil
}

func setQualityThreshold(quality *Quality, key string, value int) {
	switch key {
	case "max_test_chars":
		quality.MaxTestChars = value
	case "max_test_words":
		quality.MaxTestWords = value
	case "max_test_run_words":
		quality.MaxTestRunWords = value
	case "max_cognitive":
		quality.MaxCognitive = value
	case "max_params":
		quality.MaxParams = value
	case "new_func_loc":
		quality.NewFuncLOC = value
	case "tail_min_funcs":
		quality.TailMinFuncs = value
	}
}
