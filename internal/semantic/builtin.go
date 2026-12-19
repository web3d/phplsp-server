package semantic

import "strings"

// PHP 内置符号的最小 stub 表（phpsigfiles 的常用子集）。
// 项目符号优先级更高：hover 里仅在 w.Lookup* 未命中时才回落到本表。
// 键统一按小写存（PHP 函数/常量名大小写不敏感），desc 为签名+首句。

var builtinFuncs = map[string]string{
	"array_map":         "array_map(callable $callback, array $array, array ...$arrays): array",
	"array_filter":      "array_filter(array $array, ?callable $callback = null, int $mode = 0): array",
	"array_keys":        "array_keys(array $array, mixed $value = null, bool $strict = false): array",
	"array_values":      "array_values(array $array): array",
	"array_merge":       "array_merge(array ...$arrays): array",
	"array_search":      "array_search(mixed $needle, array $haystack, bool $strict = false): int|string|false",
	"array_key_exists":  "array_key_exists(string|int $key, array $array): bool",
	"count":             "count(array|Countable $value, int $mode = COUNT_NORMAL): int",
	"sizeof":            "sizeof(array|Countable $value, int $mode = COUNT_NORMAL): int",
	"in_array":          "in_array(mixed $needle, array $haystack, bool $strict = false): bool",
	"str_replace":       "str_replace(array|string $search, array|string $replace, array|string $subject, int &$count = null): array|string",
	"implode":           "implode(string $separator, array $array): string",
	"explode":           "explode(string $separator, string $string, int $limit = PHP_INT_MAX): array",
	"trim":              "trim(string $string, string $characters = \" \\n\\r\\t\\v\\f\"): string",
	"strlen":            "strlen(string $string): int",
	"strpos":            "strpos(string $haystack, string $needle, int $offset = 0): int|false",
	"substr":            "substr(string $string, int $offset, ?int $length = null): string",
	"sprintf":           "sprintf(string $format, mixed ...$values): string",
	"printf":            "printf(string $format, mixed ...$values): int",
	"number_format":     "number_format(float $num, int $decimals = 0, ?string $dec_point = null, ?string $thousands_sep = null): string",
	"strval":            "strval(mixed $value): string",
	"intval":            "intval(mixed $value, int $base = 10): int",
	"floatval":          "floatval(mixed $value): float",
	"str_contains":      "str_contains(string $haystack, string $needle): bool",
	"str_starts_with":   "str_starts_with(string $haystack, string $needle): bool",
	"str_ends_with":     "str_ends_with(string $haystack, string $needle): bool",
	"isset":             "isset(mixed $var, mixed ...$vars): bool",
	"empty":             "empty(mixed $var): bool",
	"is_array":          "is_array(mixed $value): bool",
	"is_string":         "is_string(mixed $value): bool",
	"is_int":            "is_int(mixed $value): bool",
	"is_numeric":        "is_numeric(mixed $value): bool",
	"is_null":           "is_null(mixed $value): bool",
	"is_object":         "is_object(mixed $value): bool",
	"var_dump":          "var_dump(mixed $value, mixed ...$values): void",
	"print_r":           "print_r(mixed $value, bool $return = false): string|true",
	"json_decode":       "json_decode(string $json, ?bool $associative = null, int $depth = 512, int $flags = 0): mixed",
	"json_encode":       "json_encode(mixed $value, int $flags = 0, int $depth = 512): string|false",
	"date":              "date(string $format, ?int $timestamp = null): string",
	"time":              "time(): int",
	"preg_match":        "preg_match(string $pattern, string $subject, ?array &$matches = null, int $flags = 0, int $offset = 0): int|false",
	"preg_replace":      "preg_replace(array|string $pattern, array|string $replacement, array|string $subject, int $limit = -1, ?int &$count = null): array|string|null",
	"file_get_contents": "file_get_contents(string $filename, bool $use_include_path = false, ?resource $context = null, int $offset = 0, ?int $length = null): string|false",
	"max":               "max(array|mixed $value, mixed ...$values): mixed",
	"min":               "min(array|mixed $value, mixed ...$values): mixed",
	"array_slice":       "array_slice(array $array, int $offset, ?int $length = null, bool $preserve_keys = false): array",
	"array_unique":      "array_unique(array $array, int $flags = SORT_STRING): array",
	"array_reverse":     "array_reverse(array $array, bool $preserve_keys = false): array",
}

var builtinConsts = map[string]string{
	"php_eol":             "PHP_EOL — 当前平台的行结束符",
	"php_version":         "PHP_VERSION — 当前 PHP 版本号",
	"php_major_version":   "PHP_MAJOR_VERSION — 主版本号",
	"php_minor_version":   "PHP_MINOR_VERSION — 次版本号",
	"php_int_max":         "PHP_INT_MAX — 平台整数上限",
	"php_int_size":        "PHP_INT_SIZE — 整数字节数",
	"directory_separator": "DIRECTORY_SEPARATOR — 路径分隔符",
	"path_separator":      "PATH_SEPARATOR — include_path 分隔符",
	"php_os":              "PHP_OS — 操作系统名",
	"true":                "true — 布尔真",
	"false":               "false — 布尔假",
	"null":                "null — 空值",
	"count_normal":        "COUNT_NORMAL — count() 默认模式",
	"count_recursive":     "COUNT_RECURSIVE — count() 递归模式",
	"sort_regular":        "SORT_REGULAR — 默认排序标志",
	"sort_numeric":        "SORT_NUMERIC — 数值排序标志",
	"sort_string":         "SORT_STRING — 字符串排序标志",
}

func builtinFunc(name string) (string, bool) {
	d, ok := builtinFuncs[strings.ToLower(name)]
	return d, ok
}

func builtinConst(name string) (string, bool) {
	d, ok := builtinConsts[strings.ToLower(name)]
	return d, ok
}
