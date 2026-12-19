package parser

// 本包把 tree-sitter CST 封装成薄 typed-AST：只做结构映射，不做语义/作用域/类型解析。
// 语义在 S2（单文件符号表）之上，跨文件在 S3/S4。

// Param 是函数/方法的形参（含构造器提升属性）。
type Param struct {
	Name      string // 含前导 `$`
	Type      string // 声明类型原文（可空）：如 "?string"、"int"、"Foo\\Bar"
	Default   bool   // 是否有默认值
	Variadic  bool
	Promoted  string // 构造器提升属性的可见性（public/protected/private/readonly 组合），非提升则为 ""
	StartByte int
	EndByte   int
	NameStart int // $ 之后的名字起点
	NameEnd   int
}

// Member 是类/接口/trait 内的成员：method / property / const。
type Member struct {
	Kind      string   // "method" | "property" | "const"
	Name      string   // property 含前导 `$`；method/const 为裸名
	Type      string   // property 的类型原文（可空）；method 不用
	Modifiers []string // public/protected/private/static/abstract/final/readonly
	Doc       string   // 关联的 docblock 原文（可空）
	Return    string   // method 返回类型原文（可空）
	Params    []Param  // method 形参
	StartByte int
	EndByte   int
	NameStart int
	NameEnd   int
}

// Decl 是一个顶层声明：class/interface/trait/enum/function。
type Decl struct {
	Kind       string // "class" | "interface" | "trait" | "enum" | "function"
	Name       string
	Namespace  string   // 声明所属命名空间（全名限定用）
	Extends    []string // class 单继承（0 或 1）；interface 可多
	Implements []string // class implements
	Doc        string   // 关联 docblock 原文
	Return     string   // function 返回类型原文
	Params     []Param  // function 形参
	Members    []Member // class/interface/trait 成员
	Cases      []string // enum 的 case 名
	Traits     []string // class 内 use TraitName
	StartByte  int
	EndByte    int
	NameStart  int
	NameEnd    int
}

// Use 是一条命名空间导入（use ...）。
type Use struct {
	Kind  string   // "normal" | "function" | "const"
	Names []string // 限定的全名（可能多个逗号分隔），已去掉前导 `\`
	Alias string   // as 别名，无则 ""
}

// File 是解析产物：一个 PHP 文件的结构化视图。
type File struct {
	Namespace string // 文件所属命名空间（含多层，不含前导 `\`），全局则为 ""
	Imports   []Use  // use 语句（含 use function / use const）
	Decls     []Decl // 顶层声明
	// 全局 define('NAME', ...) 常量名（S2 常量索引的输入之一）
	Globals []GlobalConst

	src  []byte
	tree interface{} // *sitter.Tree，供增量 Reparse；对外不暴露
}

// GlobalConst 是 define()/顶层 const 定义的全局常量。
type GlobalConst struct {
	Name      string // 常量名（不带引号）
	StartByte int
	EndByte   int
}

// Symbol 是扁平化的符号条目，供 S2 单文件索引与快照直接消费。
type Symbol struct {
	Kind      string // class/interface/trait/enum/function/method/property/const
	Name      string // property 含 `$`
	Parent    string // 成员所属的类/接口/trait 名；顶层为空
	Namespace string // 所属命名空间（全名限定用）
	Type      string // property/param 类型或 method/function 返回类型（best-effort 原文）
	Doc       string
	StartByte int
	EndByte   int
	NameStart int
	NameEnd   int
}
