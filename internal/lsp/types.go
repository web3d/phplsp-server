package lsp

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type Location struct {
	URI   string    `json:"uri"`
	Range Range     `json:"range"`
	Phpls *locTrace `json:"_phpls,omitempty"`
}

// locTrace 是 references 落点的判定溯源（spec-agent-protocol-extensions §3.2）。
// 只在 textDocument/references 的装配循环里赋值；未挂载时 omitempty 让键完全不出现。
type locTrace struct {
	// Basis 这条落点凭什么保留：anchor / typed / family / fail-open / whole-word。
	// 取值是判定过程的副产物，不是稳定枚举承诺（§7 风险 4），客户端须按未知即"无背书"处理。
	Basis string `json:"basis"`
	// Receiver 判定所依据的接收者类限定名，仅 typed/family 有值（其余省略，不放空串）。
	Receiver string `json:"receiver,omitempty"`
}

// hoverTrace 是 hover 的宿主/接收者归属溯源（§3.2 承载位表）。
// markdown 里没有这两比特：`method of \`X\“ 的 X 是接收者**短名**，声明宿主可能是祖先。
type hoverTrace struct {
	DeclClass     string `json:"declClass,omitempty"`     // 声明该成员的宿主类限定名
	ReceiverClass string `json:"receiverClass,omitempty"` // 接收者类限定名；与 declClass 不等即成员是继承来的
	// Table 声明宿主自己声明的 $tableName 字面量（切片 8 补回 §3.2 删掉的键）。
	// 硬线（spec-table-ownership-index §2.4 末段）：只在 r.Decl != nil 且限定名在手时挂；
	// 拿不到就省略键（不放空串），与 Receiver 同法。
	Table string `json:"table,omitempty"`
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type MarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type Hover struct {
	Contents MarkupContent `json:"contents"`
	Range    *Range        `json:"range,omitempty"`
	Phpls    *hoverTrace   `json:"_phpls,omitempty"`
}

type Diagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity,omitempty"`
	Message  string `json:"message"`
	Source   string `json:"source,omitempty"`
}

type ServerCapabilities struct {
	HoverProvider             bool `json:"hoverProvider,omitempty"`
	DefinitionProvider        bool `json:"definitionProvider,omitempty"`
	ReferencesProvider        bool `json:"referencesProvider,omitempty"`
	DocumentSymbolProvider    bool `json:"documentSymbolProvider,omitempty"`
	WorkspaceSymbolProvider   bool `json:"workspaceSymbolProvider,omitempty"`
	ImplementationProvider    bool `json:"implementationProvider,omitempty"`
	TypeDefinitionProvider    bool `json:"typeDefinitionProvider,omitempty"`
	FoldingRangeProvider      bool `json:"foldingRangeProvider,omitempty"`
	DocumentHighlightProvider bool `json:"documentHighlightProvider,omitempty"`
	// 以下能力既可为 bool 也可为对象，故用 any。
	CompletionProvider     any `json:"completionProvider,omitempty"`
	SignatureHelpProvider  any `json:"signatureHelpProvider,omitempty"`
	RenameProvider         any `json:"renameProvider,omitempty"`
	SemanticTokensProvider any `json:"semanticTokensProvider,omitempty"`
	DiagnosticProvider     any `json:"diagnosticProvider,omitempty"`
	// Experimental 是 LSP 3.17 为能力协商预留的正经字段（spec-agent-protocol-extensions §2 红线一）：
	// 只用来通告 `$/phpls/*` 非标准出口，标准客户端不认识就直接忽略。
	Experimental any `json:"experimental,omitempty"`
}

// CompletionOptions 声明补全触发字符。
type CompletionOptions struct {
	TriggerCharacters []string `json:"triggerCharacters,omitempty"`
	ResolveProvider   bool     `json:"resolveProvider,omitempty"`
}

// SignatureHelpOptions 声明签名帮助触发字符。
type SignatureHelpOptions struct {
	TriggerCharacters   []string `json:"triggerCharacters,omitempty"`
	RetriggerCharacters []string `json:"retriggerCharacters,omitempty"`
}

// RenameOptions 声明支持 prepareRename。
type RenameOptions struct {
	PrepareProvider bool `json:"prepareProvider,omitempty"`
}

// SemanticTokensOptions 声明全量 semantic tokens 能力及图例。
type SemanticTokensOptions struct {
	Legend SemanticTokensLegend `json:"legend"`
	Full   bool                 `json:"full,omitempty"`
}

// SemanticTokensLegend 定义 tokenType/tokenModifier 的顺序（索引即协议编号）。
type SemanticTokensLegend struct {
	TokenTypes     []string `json:"tokenTypes"`
	TokenModifiers []string `json:"tokenModifiers"`
}

// SemanticTokens 是 textDocument/semanticTokens/full 的结果（5 元组扁平数组）。
type SemanticTokens struct {
	ResultID string `json:"resultId,omitempty"`
	Data     []int  `json:"data"`
}

// DocumentHighlight 是同一文档内的符号高亮。
type DocumentHighlight struct {
	Range Range `json:"range"`
	Kind  int   `json:"kind,omitempty"`
}

// 高亮类型（对齐 LSP DocumentHighlightKind）。
const (
	HiText  = 1
	HiRead  = 2
	HiWrite = 3
)

// PublishDiagnosticsParams 是 window 侧 publishDiagnostics 通知体。
type PublishDiagnosticsParams struct {
	URI         string       `json:"uri"`
	Version     int          `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// DiagnosticOptions 声明拉取式诊断能力（本项目推 sendNotification）。
type DiagnosticOptions struct {
	Identifier            string `json:"identifier,omitempty"`
	InterFileDependencies bool   `json:"interFileDependencies,omitempty"`
	WorkspaceDiagnostics  bool   `json:"workspaceDiagnostics,omitempty"`
}

// Semantic token type 编号（须与 SemanticTokensLegend.TokenTypes 顺序一致）。
// 采用 LSP 标准图例顺序，对齐 NetBeans 服务的 SEMANTIC_TOKEN_TYPES。
const (
	TokNamespace     = 0
	TokType          = 1
	TokClass         = 2
	TokEnum          = 3
	TokInterface     = 4
	TokStruct        = 5
	TokTypeParameter = 6
	TokParam         = 7
	TokVariable      = 8
	TokProperty      = 9
	TokEnumMember    = 10
	TokEvent         = 11
	TokFunction      = 12
	TokMethod        = 13
	TokMacro         = 14
	TokKeyword       = 15
	TokModifier      = 16
	TokComment       = 17
	TokString        = 18
	TokNumber        = 19
	TokRegexp        = 20
	TokOperator      = 21
	TokDecorator     = 22
)

// PrepareRenameResult 是 textDocument/prepareRename 的返回体（对齐 NB：range + placeholder）。
type PrepareRenameResult struct {
	Range       Range  `json:"range"`
	Placeholder string `json:"placeholder"`
}

// DocumentDiagnosticReport 是拉取式诊断（LSP 3.17 textDocument/diagnostic）结果。
type DocumentDiagnosticReport struct {
	Kind  string       `json:"kind"` // "full"
	Items []Diagnostic `json:"items"`
}

type InitializeResult struct {
	Capabilities ServerCapabilities `json:"capabilities"`
}

// DocumentSymbol 是文档大纲（两级：类→成员）。
type DocumentSymbol struct {
	Name           string           `json:"name"`
	Kind           int              `json:"kind"` // SymbolKind
	Range          Range            `json:"range"`
	SelectionRange Range            `json:"selectionRange"`
	Detail         string           `json:"detail,omitempty"`
	Children       []DocumentSymbol `json:"children,omitempty"`
}

// SymbolKind 子集（对齐 LSP）。
const (
	SymFile      = 1
	SymFunction  = 12
	SymClass     = 5
	SymInterface = 11
	SymConstant  = 14
	SymField     = 8
	SymMethod    = 6
	SymProperty  = 7
	SymEnum      = 10
	SymNamespace = 3
)

// WorkspaceSymbol 用于 workspace/symbol 结果。
type WorkspaceSymbol struct {
	Name     string   `json:"name"`
	Kind     int      `json:"kind"`
	Location Location `json:"location"`
}

// FoldingRange 是 textDocument/foldingRange 结果。
type FoldingRange struct {
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Kind      string `json:"kind,omitempty"`
}

// CompletionItem 子集。
type CompletionItem struct {
	Label string `json:"label"`
	Kind  int    `json:"kind,omitempty"`
}

// CompletionList 是 textDocument/completion 的线返回（对齐 NB：items + isIncomplete）。
type CompletionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

// SignatureInformation 子集。
type SignatureInformation struct {
	Label string `json:"label"`
}

type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

// WorkspaceEdit 用于 rename。
type WorkspaceEdit struct {
	Changes map[string][]TextEdit `json:"changes"`
}

type RenameParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
	NewName  string   `json:"newName"`
}
