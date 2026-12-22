package zentao

import "strings"

// On this ZenTao instance the "操作系统" field is customised into a coarse
// problem category that mirrors the leading digit of the bug type label:
// 1.1 代码实现错误 belongs to 1.代码实现错误, 10.5 配置相关 belongs to
// 10.安装部署. Callers that only know the bug type can therefore omit os.
var bugTypeOS = map[string]string{
	// 1. 代码实现错误
	"codeerror":                     "codeerr",
	"missing_development":           "codeerr",
	"delete_test_code":              "codeerr",
	"plug_in":                       "codeerr",
	"database_field_value_check":    "codeerr",
	"pagination":                    "codeerr",
	"importing_and_exporting_check": "codeerr",
	"not_self_tested":               "codeerr",

	// 2. 需求问题
	"designdefect":                "requirements",
	"unclear_requirements_design": "requirements",
	"implied_business_logic":      "requirements",

	// 3. 界面优化
	"remove_spaces_from_input_data": "optimize",
	"input_date_check":              "optimize",
	"interfacedatavalidation":       "optimize",

	// 4. 兼容问题
	"browser_version": "compatible",
	"browser":         "compatible",
	"android":         "compatible",
	"ios":             "compatible",

	// 5. 环境问题
	"server_404":         "env",
	"network":            "env",
	"third_party_system": "env",
	"db_error":           "env",

	// 6. 安全相关
	"sensitive_data":           "perf",
	"security_verification":    "perf",
	"security_vulnerabilities": "perf",

	// 7. 性能问题
	"slow_interface": "performan",
	"slow_query":     "performan",
	"performance":    "performan",

	// 8. 代码规范
	"standard":                     "specification",
	"interface_specification":      "specification",
	"code_specification_exception": "specification",

	// 9. 用户体验
	"interaction_design": "ue",
	"ue":                 "ue",

	// 10. 安装部署
	"code_merge_error":  "deploy",
	"missing_init_menu": "deploy",
	"missing_sql":       "deploy",
	"missing_deploy":    "deploy",
	"config":            "deploy",

	// 其他
	"other": "oth",
}

// ResolveBugOS maps a bug type to the matching 操作系统 value, returning ""
// when the type is not one this instance knows about.
func ResolveBugOS(bugType string) string {
	return bugTypeOS[strings.TrimSpace(bugType)]
}

// bugOSByType keeps only the mappings whose os value actually exists in the
// product's own os enum, so callers do not receive dead values.
func bugOSByType(osOptions []Option) map[string]string {
	if len(osOptions) == 0 {
		return nil
	}
	valid := make(map[string]bool, len(osOptions))
	for _, option := range osOptions {
		valid[option.Value] = true
	}
	result := make(map[string]string, len(bugTypeOS))
	for bugType, os := range bugTypeOS {
		if valid[os] {
			result[bugType] = os
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
