package lsp

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/jsonrpc"
	"github.com/web3d/phplsp-server/internal/parser"
	"github.com/web3d/phplsp-server/internal/positions"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// baseName 取 URI/路径的末段（去 file:// 前缀与查询串）。
func baseName(uri string) string {
	s := strings.TrimPrefix(uri, "file://")
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndexAny(s, "/\\"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

type docState struct {
	src    []byte
	f      *parser.File // light 文档为 nil（AST 已释放）
	fi     *index.FileIndex
	mapper *positions.Mapper
	open   bool // true=编辑器打开保留 AST；false=仅扫描、用完即释放 AST
}

// Server 是一个可用的 LSP 服务：文档同步 + 索引 + hover/definition。
type Server struct {
	rpc  *jsonrpc.Server
	ws   *index.Workspace
	docs map[string]*docState
	// root 是工作区根目录（initialize 参数解析所得），供跨文件索引与按需读盘用。
	root string
	// indexed 标记已做过一次全量目录扫描，避免重复。
	indexed bool
	// warmScan 记录最近一次 scanWorkspace 是否命中了磁盘索引缓存（loadCache 成功）。
	// 仅供测试观测（docs/spec-harness-consolidation.md §6 的冷/热一致性哨兵），不参与任何行为分支。
	warmScan bool
	// manifest 记录已索引文件的磁盘 size+mtime，供 warm 启动增量跳过未变更文件（P1）。
	manifest map[string]fileStat
	// dirty 标记自上次落盘后索引有变更，saveCache 据此决定是否写盘。
	dirty bool
	// evictScanSrc 为真时扫描文件不常驻 src+mapper（见 docs/spec-scan-src-eviction.md）：
	// references/rename 等按需从磁盘读取、用完即弃。默认 false（行为与既往一致）。
	evictScanSrc bool
	// 成员引用类型过滤的可观测计数（docs/spec-typed-member-refs.md §3.3 第 6 条）：
	// 只在查询侧累加，不影响索引规模。
	typedRefQueries int // 实际执行了过滤的成员查询次数
	// typedRefSkipped 口径已收窄为"因类规模上限**整查询放弃**"（docs/spec-typedref-budget.md §4）：
	// 候选条数/文件数超限不再整体放弃，改成下面的"部分收窄"两项分开计账
	// （对齐 members 侧 refsBudgetSkipped 的先例）。
	typedRefSkipped   int // 类规模超限导致整查询放弃的次数
	typedRefPartial   int // 有落点因解析额度未判定的查询次数
	typedRefUnjudged  int // 因额度被保留、未判定的成员位点累计条数
	typedRefDropped   int // 被类型过滤判掉的候选落点累计数
	keywordRefRejects int // 关键字位点被直接判空的次数
	// 成员声明出口的可见截断计数（docs/spec-agent-protocol-extensions.md §3.5）。
	membersQueries    int // members 查询次数
	membersTruncated  int // 因 limit 被截断的查询次数
	membersRefSkipped int // withRefs 超预算、只回声明位的次数
	// 列位点出口（docs/spec-impact-exit §8.2 第 5 条）：不加计数就无从自查"看起来建好了但全空"。
	impactQueries      int // impact 查询次数
	impactTruncated    int // 因 limit 被截断的 impact 查询次数
	impactBudgetSkip   int // 候选文件触线性扫上限、整次放弃的 impact 查询次数
	impactFilesScanned int // 累计真正解析过的候选文件数（成本靶的实测面，§6.1）
	// 请求侧过滤位（docs/spec-request-side-filters.md §2.3/§2.4）：删了条目就要说得出来。
	// 口径与 TypedRefDropped/MembersTruncated 一致——进程累计，非逐响应，作差才归因到单次请求。
	refsScopeFiltered int // references 带 scope=first 时被丢弃的依赖域落点条数累计
	refsScopeUnknown  int // references 收到过"非空且非 first"的 scope 值的次数累计
	// refSessionsOutstanding 当前未 close 的 refSession 条数（spec-agent-protocol-extensions §3.8 第 3 条）。
	// 生命周期本该等于一次请求，但 close 漏掉时缓存挂在栈上无人可见，故成对计数换成可观测水位。
	refSessionsOutstanding int
}

func NewServer() *Server {
	s := &Server{
		rpc:  jsonrpc.NewServer(),
		ws:   index.New(),
		docs: map[string]*docState{},
	}
	s.register()
	return s
}

func (s *Server) Serve(r io.Reader, w io.Writer) error {
	return s.rpc.Serve(r, w)
}

func (s *Server) register() {
	s.rpc.Register("initialize", s.onInitialize)
	s.rpc.Register("initialized", s.onInitialized)
	s.rpc.Register("shutdown", func(json.RawMessage) (any, error) {
		s.saveCache() // 落盘增量索引 + manifest（P1）
		return nil, nil
	})
	s.rpc.Register("textDocument/didOpen", s.onDidOpen)
	s.rpc.Register("textDocument/didChange", s.onDidChange)
	s.rpc.Register("textDocument/didClose", s.onDidClose)
	s.rpc.Register("textDocument/didSave", noop)
	s.rpc.Register("textDocument/hover", s.onHover)
	s.rpc.Register("textDocument/definition", s.onDefinition)
	s.rpc.Register("textDocument/typeDefinition", s.onTypeDefinition)
	s.rpc.Register("textDocument/documentSymbol", s.onDocumentSymbol)
	s.rpc.Register("workspace/symbol", s.onWorkspaceSymbol)
	s.rpc.Register("textDocument/foldingRange", s.onFoldingRange)
	s.rpc.Register("textDocument/references", s.onReferences)
	s.rpc.Register("textDocument/prepareRename", s.onPrepareRename)
	s.rpc.Register("textDocument/rename", s.onRename)
	s.rpc.Register("textDocument/implementation", s.onImplementation)
	s.rpc.Register("textDocument/documentHighlight", s.onDocumentHighlight)
	s.rpc.Register("textDocument/semanticTokens/full", s.onSemanticTokens)
	s.rpc.Register("textDocument/completion", s.onCompletion)
	s.rpc.Register("textDocument/signatureHelp", s.onSignatureHelp)
	s.rpc.Register("textDocument/diagnostic", s.onDiagnostic)
	s.rpc.Register("$/phpls/stats", s.onStats)     // 只读诊断出口，不进 capabilities
	s.rpc.Register("$/phpls/members", s.onMembers) // 只读成员声明出口，经 experimental 通告
	s.rpc.Register("$/phpls/table", s.onTable)     // 只读表归属查询出口（切片 8），经 experimental 通告
	s.rpc.Register("$/phpls/impact", s.onImpact)   // 只读列位点出口（docs/spec-impact-exit §3），经 experimental 通告
	s.rpc.SetOnExit(func() {})
}

func noop(json.RawMessage) (any, error) { return nil, nil }

// InitializeParams 只取本项目用得到的字段。
type InitializeParams struct {
	RootURI string `json:"rootUri"`
	Params  struct {
		TextDocument struct {
			PublishDiagnostics bool `json:"publishDiagnostics"`
		} `json:"textDocument"`
	} `json:"initializationOptions"`
	WorkspaceFolders []struct {
		URI string `json:"uri"` // LSP 3.17 WorkspaceFolder 字段名是 uri，写成 url 会让本分支恒空
	} `json:"workspaceFolders"`
}

func (s *Server) onInitialize(p json.RawMessage) (any, error) {
	var ip InitializeParams
	if len(p) > 0 {
		_ = json.Unmarshal(p, &ip)
	}
	// 工作区根：优先第一个 workspaceFolder，其次 rootUri。
	if roots := ip.WorkspaceFolders; len(roots) > 0 && roots[0].URI != "" {
		s.root = uriToPath(roots[0].URI)
	} else if ip.RootURI != "" && ip.RootURI != "file:///" && ip.RootURI != "null" {
		s.root = uriToPath(ip.RootURI)
	}
	s.evictScanSrc = evictScanSrcFromEnv()
	return InitializeResult{Capabilities: ServerCapabilities{
		HoverProvider:             true,
		DefinitionProvider:        true,
		TypeDefinitionProvider:    true,
		ImplementationProvider:    true,
		ReferencesProvider:        true,
		DocumentSymbolProvider:    true,
		WorkspaceSymbolProvider:   true,
		FoldingRangeProvider:      true,
		DocumentHighlightProvider: true,
		CompletionProvider: CompletionOptions{
			TriggerCharacters: []string{"->", ":"},
		},
		SignatureHelpProvider: SignatureHelpOptions{
			TriggerCharacters:   []string{"(", ","},
			RetriggerCharacters: []string{","},
		},
		RenameProvider: RenameOptions{PrepareProvider: true},
		SemanticTokensProvider: SemanticTokensOptions{
			Legend: semanticLegend(),
			Full:   true,
		},
		DiagnosticProvider: DiagnosticOptions{
			Identifier:            "php-parser",
			InterFileDependencies: false,
			WorkspaceDiagnostics:  false,
		},
		Experimental: map[string]any{
			"phpls": map[string]any{
				"members": true, "stats": true, "lineBase": 1, "colBase": 1,
				// 只通告"有没有"，不把 basis 取值列表写进 capabilities：
				// 写了就成了枚举承诺，与 §7 风险 4（取值是判定副产物、须允许新增）直接冲突。
				// 同样地，这两个 true 只说"服务端会发这个键"，不是"客户端已验证容忍"——
				// 后者 §3.2.4 至今只有协议层推理，编辑器人工补验未做。
				"refsBasis": true, "hoverTrace": true,
				"table":  true, // $/phpls/table（docs/spec-table-ownership-index §2.4）
				"impact": true, // $/phpls/impact（docs/spec-impact-exit §3）：只通告"有没有"，理由同 table
				// requestScope 只表示"references params 会读 _phpls.scope"（spec-request-side-filters §3）。
				// 不构成任何客户端兼容性承诺；编辑器人工补验未做，口径同 refsBasis 上面那段。
				"requestScope": true,
			},
		},
	}}, nil
}

// onInitialized 在客户端确认初始化后，扫描工作区把项目里的 PHP 文件索引进来，
// 使跨文件 definition / references / completion 无需先打开目标文件即可命中。
func (s *Server) onInitialized(json.RawMessage) (any, error) {
	s.scanWorkspace()
	return nil, nil
}

type didOpenParams struct {
	TextDocument struct {
		URI  string `json:"uri"`
		Text string `json:"text"` // LSP: DidOpenTextDocumentParams.text 嵌在 textDocument 内
	} `json:"textDocument"`
}

func (s *Server) onDidOpen(p json.RawMessage) (any, error) {
	var dp didOpenParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	s.loadFull(dp.TextDocument.URI, []byte(dp.TextDocument.Text))
	s.publishDiagnostics(dp.TextDocument.URI)
	return nil, nil
}

type didChangeParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	ContentChanges []struct {
		Text string `json:"text"`
	} `json:"contentChanges"`
}

func (s *Server) onDidChange(p json.RawMessage) (any, error) {
	var dp didChangeParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	// 采用 Full 同步：取最后一次全量 text。
	if len(dp.ContentChanges) == 0 {
		return nil, nil
	}
	s.loadFull(dp.TextDocument.URI, []byte(dp.ContentChanges[len(dp.ContentChanges)-1].Text))
	s.publishDiagnostics(dp.TextDocument.URI)
	return nil, nil
}

type uriParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
}

func (s *Server) onDidClose(p json.RawMessage) (any, error) {
	var up uriParams
	if err := json.Unmarshal(p, &up); err != nil {
		return nil, err
	}
	// 关闭编辑器文档 → 降级为轻态：释放 AST 但保留 src+fi，使跨文件 references 仍命中
	// （项目里的文件不因"曾在编辑器打开"而在关闭后从索引消失）。
	if d, ok := s.docs[up.TextDocument.URI]; ok {
		d.closeAST()
		d.open = false
		s.dirty = true
	}
	// 清空该文件的诊断（LSP 约定：关闭后不再报错）。
	_ = s.rpc.Notify("textDocument/publishDiagnostics", PublishDiagnosticsParams{
		URI: up.TextDocument.URI, Diagnostics: []Diagnostic{},
	})
	return nil, nil
}

// publishDiagnostics 依据解析出的语法错误节点，向客户端推送该文件的诊断。
func (s *Server) publishDiagnostics(uri string) {
	_ = s.rpc.Notify("textDocument/publishDiagnostics", PublishDiagnosticsParams{
		URI: uri, Diagnostics: s.buildDiagnostics(uri),
	})
}

// buildDiagnostics 把某已打开文档的语法错误节点归一化为 LSP 诊断（对齐 NB：severity=Error, source=php-parser）。
func (s *Server) buildDiagnostics(uri string) []Diagnostic {
	d := s.docs[uri]
	if d == nil || d.f == nil {
		return []Diagnostic{}
	}
	errs := d.f.SyntaxErrors()
	out := make([]Diagnostic, 0, len(errs))
	for _, e := range errs {
		a, b := d.mapper.ByteRange(e.StartByte, e.EndByte)
		// tree-sitter 合成节点常零宽，给个最小可见跨度。
		if a.Line == b.Line && a.Character == b.Character {
			b.Character++
		}
		msg := "语法错误"
		if e.Missing {
			msg = "缺少 token 或语句未闭合"
		}
		out = append(out, Diagnostic{
			Range: Range{
				Start: Position{Line: a.Line, Character: a.Character},
				End:   Position{Line: b.Line, Character: b.Character},
			},
			Severity: 1, // Error
			Message:  msg,
			Source:   "php-parser",
		})
	}
	return out
}

// onDiagnostic 是拉取式诊断（LSP 3.17 textDocument/diagnostic），返回 DocumentDiagnosticReport。
func (s *Server) onDiagnostic(p json.RawMessage) (any, error) {
	var up uriParams
	if err := json.Unmarshal(p, &up); err != nil {
		return nil, err
	}
	return DocumentDiagnosticReport{Kind: "full", Items: s.buildDiagnostics(up.TextDocument.URI)}, nil
}

// loadFull 解析并保留 AST：编辑器打开的文档（hover/completion/signature 等需 AST）。
// 替换旧 docState 前先 Close 旧树，修掉 didChange 全量重载的每编辑一棵泄漏。
func (s *Server) loadFull(uri string, src []byte) {
	if old, ok := s.docs[uri]; ok {
		s.ws.RemoveFile(uri)
		old.closeAST()
	}
	f, err := parser.Parse(src)
	if err != nil {
		return
	}
	fi := index.BuildFile(uri, f)
	s.ws.AddFile(fi)
	s.ws.IndexRefs(fi, src)
	s.docs[uri] = &docState{src: src, f: f, fi: fi, mapper: positions.NewMapper(src), open: true}
	s.dirty = true
}

// loadLight 只为扫描建符号索引：Parse→BuildFile 后立即 Close 释放 tree-sitter C 树，
// docState 不驻留 *parser.File（f=nil）。保留 src+mapper 供 references/rename 文本扫描与位置换算。
// FileIndex 只存从 AST 拷贝出的 int/string，Close 后仍完整可用（已核实 BuildFile 不引用 tree）。
func (s *Server) loadLight(uri string, src []byte) {
	if old, ok := s.docs[uri]; ok {
		s.ws.RemoveFile(uri)
		old.closeAST()
	}
	f, err := parser.Parse(src)
	if err != nil {
		return
	}
	fi := index.BuildFile(uri, f)
	s.ws.AddFile(fi)
	s.ws.IndexRefs(fi, src) // 全局倒排：扫一次 src 填 postings，不持有任何 src 子串
	f.Close()               // 用完即还 cgo 内存，不必等 finalizer/GC
	d := &docState{fi: fi, open: false}
	if !s.evictScanSrc {
		// keep（默认）：常驻 src+mapper 供 references 全文扫与位置换算。
		// 注意 Mapper 自身持有同一 src backing，故 evict 时二者必须一起不留才真省内存。
		d.src = src
		d.mapper = positions.NewMapper(src)
	}
	s.docs[uri] = d
	s.dirty = true
}

// closeAST 释放某 docState 驻留的解析树（若有），幂等。
func (d *docState) closeAST() {
	if d != nil && d.f != nil {
		d.f.Close()
		d.f = nil
	}
}

type hoverParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

func (s *Server) onHover(p json.RawMessage) (any, error) {
	var hp hoverParams
	if err := json.Unmarshal(p, &hp); err != nil {
		return nil, err
	}
	d := s.docs[hp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(hp.Position.Line, hp.Position.Character)
	r := semantic.HoverAt(d.f, d.fi, s.ws, d.src, off)
	if r == nil {
		return nil, nil
	}
	md := s.format(r)
	if md == "" {
		return nil, nil
	}
	return Hover{Contents: MarkupContent{Kind: "markdown", Value: md}, Phpls: s.hoverTraceOf(r)}, nil
}

// hoverTraceOf 从既有 Result 局部量里取限定名，不额外解析（§3.2 实现约束）。
// 两个键都拿不到时返回 nil ⇒ 整个 _phpls 键不出现，而不是回一个空壳（§2 红线 4）。
func (s *Server) hoverTraceOf(r *semantic.Result) *hoverTrace {
	if r == nil {
		return nil
	}
	t := &hoverTrace{}
	if r.Decl != nil {
		t.DeclClass = r.Decl.Qualified
		// 切片 8 补回 §3.2 删掉的表名键。硬线（spec-table-ownership-index §2.4 末段）：
		// 只有声明宿主限定名在手才查——LookupClass 是 O(1) map 读、不是解析，
		// 但"靠猜出来的接收者"（如 M('x')）这条链上没有字面量归属可背书，不为它补 table。
		if t.DeclClass != "" {
			if ci := s.ws.LookupClass(t.DeclClass); ci != nil {
				t.Table = ci.Table // 空串经 omitempty 省略，不放键（与 Receiver 同法）
			}
		}
	}
	t.ReceiverClass = r.RecvQualified
	if t.DeclClass == "" && t.ReceiverClass == "" {
		return nil
	}
	return t
}

func (s *Server) format(r *semantic.Result) string {
	var b strings.Builder
	switch r.Kind {
	case semantic.KindProperty:
		// $this->prop / obj->prop：NB 用 "property of `Class`"。
		fmt.Fprintf(&b, "property %s", r.Name)
		if r.Class != "" {
			fmt.Fprintf(&b, " — property of `%s`", r.Class)
		}
		if r.Type != "" {
			fmt.Fprintf(&b, ": %s", r.Type)
		}
	case semantic.KindMethod:
		fmt.Fprintf(&b, "method %s", r.Name)
		if r.Class != "" {
			fmt.Fprintf(&b, " — method of `%s`", r.Class)
		}
		if r.Type != "" {
			fmt.Fprintf(&b, ": %s", r.Type)
		}
	case semantic.KindFunction:
		fmt.Fprintf(&b, "function %s", r.Name)
		if r.Type != "" {
			fmt.Fprintf(&b, ": %s", r.Type)
		}
		if r.Builtin {
			b.WriteString("\n\nPHP 内置函数（phpsigfiles stub）")
		} else {
			b.WriteString("\n\n全局函数")
		}
	case semantic.KindClass:
		name := r.Name
		if r.Decl != nil && r.Decl.Qualified != "" {
			name = r.Decl.Qualified
		}
		fmt.Fprintf(&b, "class %s", name)
	case semantic.KindConstant:
		fmt.Fprintf(&b, "const %s", r.Name)
		if r.Class != "" {
			fmt.Fprintf(&b, "，定义于 %s", r.Class)
			b.WriteString("\n\n类常量")
		} else if r.Builtin {
			b.WriteString("\n\nPHP 内置常量（phpsigfiles stub）")
		} else {
			b.WriteString("\n\n类常量")
		}
	case semantic.KindLocal:
		fmt.Fprintf(&b, "$%s", strings.TrimPrefix(r.Name, "$"))
		if r.Type != "" {
			fmt.Fprintf(&b, " : %s", r.Type)
		}
		b.WriteString("\n\n局部变量")
		switch {
		case r.Inline:
			b.WriteString("，类型由行内 @var 注解声明")
		case r.TypeFile != "":
			// 仅当推断出「类」类型时才走 NB 的类型推断措辞。
			b.WriteString("，类型由赋值推断")
		case r.RHS != "":
			b.WriteString("，赋值 `" + truncExpr(r.RHS) + "`")
			if r.Type == "" {
				b.WriteString("（类型未能推断）")
			}
		}
		if r.Type != "" && r.TypeFile != "" {
			fmt.Fprintf(&b, "，类型定义于 %s", baseName(r.TypeFile))
		}
	case semantic.KindParam:
		fmt.Fprintf(&b, "$%s", strings.TrimPrefix(r.Name, "$"))
		if r.Type != "" {
			fmt.Fprintf(&b, " : %s", r.Type)
		}
		b.WriteString("\n\n参数")
		switch {
		case r.ViaDoc:
			b.WriteString("（类型来自 @param 注释）")
		case r.Typed:
			b.WriteString("（原生类型声明）")
		default:
			b.WriteString("（未声明类型）")
		}
		if r.Owner != "" {
			fmt.Fprintf(&b, "，属于 `%s()`", r.Owner)
		}
	case semantic.KindPropDecl:
		fmt.Fprintf(&b, "$%s", strings.TrimPrefix(r.Name, "$"))
		if r.Type != "" {
			fmt.Fprintf(&b, " : %s", r.Type)
		}
		b.WriteString("\n\nclass property")
		if r.Type == "" {
			b.WriteString("（未声明类型）")
		}
		if r.Default != "" {
			b.WriteString("，默认值 `" + truncExpr(r.Default) + "`")
		}
		if owner := shortName(r.Owner); owner != "" {
			fmt.Fprintf(&b, " — property of `%s`", owner)
		} else if r.Class != "" {
			fmt.Fprintf(&b, " — property of `%s`", r.Class)
		}
	case semantic.KindConstDecl:
		fmt.Fprintf(&b, "const %s", r.Name)
		if r.Owner != "" {
			fmt.Fprintf(&b, "\n\nclass constant of `%s`", r.Owner)
		} else {
			b.WriteString("\n\nclass constant")
		}
	}
	if first := semantic.FirstLine(r.Doc); first != "" {
		b.WriteString("\n\n")
		b.WriteString(first)
	}
	// spec-hover-nb-wording 第 1 片（§2.3）：NB 成员 hover 的 ", declared in <basename>" 尾串。
	// 文件来源固定为声明条目 r.Decl.URI（§2.4-c，与基线链式路径 :1011 的"接收者文件"取法相反；
	// 基线两条成员路径本就互斥，见 §2.4-d），位置在 docblock 摘要之后（§2.4-b）。
	// Decl==nil 或 URI=="" ⇒ 整段不出现，绝不印 `declared in ` 空尾（§2.3 第三条，
	// 靶 unit TestDeclaredInSuffixOmitsMissingDecl）。
	// KindFunction 不加（§4 第 3 条：基线 :742 是另一介词"定义于"、Go 该路径无文件信息）；
	// KindLocal/KindParam 不加（§4 第 2 条：基线 :1449 的对应物「，类型定义于」已在 KindLocal 分支）。
	switch r.Kind {
	case semantic.KindMethod, semantic.KindProperty, semantic.KindPropDecl, semantic.KindConstDecl, semantic.KindConstant:
		if r.Decl != nil && r.Decl.URI != "" {
			b.WriteString(", declared in " + baseName(r.Decl.URI))
		}
	}
	return b.String()
}

func truncExpr(s string) string {
	if len(s) > 40 {
		return s[:37] + "..."
	}
	return s
}

type defParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

func (s *Server) onDefinition(p json.RawMessage) (any, error) {
	var dp defParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	d := s.docs[dp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(dp.Position.Line, dp.Position.Character)
	// 与内部测试路径一致：符号走 Decl 位置，变量走作用域内最近绑定，
	// locOf 支持按需读盘解析未打开的目标文件。
	locs := s.definitionLocs(dp.TextDocument.URI, off)
	if len(locs) == 0 {
		return nil, nil
	}
	return locs, nil
}

// HoverValue 直接算某 uri/行/列的 hover markdown（集成测试与非协议调用用）。
func (s *Server) HoverValue(uri string, line, character int) (string, bool) {
	d := s.docs[uri]
	if d == nil {
		return "", false
	}
	off := d.mapper.PosToByte(line, character)
	r := semantic.HoverAt(d.f, d.fi, s.ws, d.src, off)
	if r == nil {
		return "", false
	}
	md := s.format(r)
	return md, md != ""
}

// OpenDocument 载入并索引一个文件（供 CLI selftest 与集成测试直接调用）。
func (s *Server) OpenDocument(uri string, src []byte) { s.loadFull(uri, src) }

// HoverByteOff 按字节偏移算 hover markdown。
func (s *Server) HoverByteOff(uri string, off int) (string, bool) {
	md, _, ok := s.hoverTraceByteOff(uri, off)
	return md, ok
}

// hoverTraceByteOff 同 HoverByteOff，另把溯源结构一并回给内部 harness。
// 线 harness 直接读 result._phpls，不需要这条出口；它存在的意义是让 markdown 面看不到的
// declClass/receiverClass 也能进内部断言（spec-agent-protocol-extensions §5.1）。
func (s *Server) hoverTraceByteOff(uri string, off int) (string, *hoverTrace, bool) {
	d := s.docs[uri]
	if d == nil {
		return "", nil, false
	}
	r := semantic.HoverAt(d.f, d.fi, s.ws, d.src, off)
	if r == nil {
		return "", nil, false
	}
	md := s.format(r)
	return md, s.hoverTraceOf(r), md != ""
}
