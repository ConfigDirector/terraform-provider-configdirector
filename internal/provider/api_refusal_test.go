package provider

import (
	"fmt"
	"net/http"
	"regexp"
)

func apiRefusesField(field string, namesInMessage ...string) *regexp.Regexp {
	return apiRefusal(http.StatusBadRequest, fmt.Sprintf(`"name":%q`, field), namesInMessage...)
}

func apiRefusesAsInUse(code string, dependentConfigKey string) *regexp.Regexp {
	return apiRefusal(http.StatusConflict, fmt.Sprintf(`"code":%q`, code), dependentConfigKey)
}

func apiRefusal(statusCode int, reason string, names ...string) *regexp.Regexp {
	pattern := fmt.Sprintf(`status\s+%d:[\s\S]*%s`, statusCode, regexp.QuoteMeta(reason))
	for _, name := range names {
		pattern += `[\s\S]*` + regexp.QuoteMeta(name)
	}
	return regexp.MustCompile(pattern)
}
