package lsp

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
)

// 本文件实现 docs/spec-impact-exit.md §4.2：给 `$/phpls/members` 加 B1 平级段 `live`。
//
// `$/phpls/members` 的 items 段是**声明面**（按名/按宿主列声明），live 段是**生效面**
// （按 §4.1 的 loader 规则判定"运行期哪条声明活着"）。两段平级、互不改写（§4.2 的平级段论证）。
//
// 红线（spec §0 + §11.1 拍板）：
//   - Q4：`withLive` 默认 false ⇒ 既有响应逐字不变（live 键压根不出现）；
//   - Q5：查询期线性扫，不 bump IDXVersion、不新增常驻结构；
//   - 只读：不 ensureDoc、不回填索引，取源码走 docBytes（同 impact.go 的口径）；
//   - 空集一律 [] 不是 null；排序全确定性（file 升序 → line 升序，§8.3）；
//   - §0 红线"basis 六值枚举不扩"：§4.2 样例把 live.basis 写成 "convention"（第七个对外取值），
//     与本片"不许扩枚举"的硬约束冲突。这里取既有枚举中语义即"句柄/约定推定"的 fail-open
//     （internal/lsp/table.go:66 的注释口径），约定身份由 rule 字段承载。冲突点已写进交付报告。
//
// loader 判据（对应 spec §4.1 的逐条行号取证；权威复述见
// testdata/agent/results/2026-12-18-round7-beta/main-verification.md §6）：
//   - 合并集 = helper::ls($modelExtPath,'.php') 的**非递归 glob** ⇒ 只有深度 1 的 *.php 参与（条 9/10）；
//   - ext/model/class/** 不进合并集，但由 model::loadExtension 二跳载入（条 14）⇒ 不是死码；
//   - ext/model/hook/<meth>.<x>.php 参与合并，但只按文件名取方法名、往既有方法体第一个 { 之后前插，
//     方法不存在则整件跳过 ⇒ **不产生声明行**（条 10/13）；
//   - glob 返回序 PHP 语言层未承诺 ⇒ 同方法命中多个 ext 件时不许挑一条冒充闭合（§4.1 结论段）。

// live 段的规则标识（§4.2 样例的 rule 字段）。
const liveRuleZentaoMerge = "zentao-ext-model-merge"

// excluded[].reason 取值面（§4.2 的四值 + §7.2 N2 补的 hook-inert）。
const (
	liveReasonNotMergedClass = "not-merged:ext/model/class" // 条 14：class/ 不参与合并
	liveReasonOverridden     = "overridden-by-ext"          // 宿主族内声明被合并件覆盖
	liveReasonHookBody       = "hook-only-body"             // 条 13：hook 只改方法体，不产声明行
	liveReasonHookInert      = "hook-inert"                 // 条 13 的 method_exists 门不过 ⇒ 整件跳过
	liveReasonOrderUnstable  = "order-unstable"             // 同方法命中多个 ext 件，glob 序无承诺
)

// liveExcluded 是一条"被规则判掉的候选"＋判掉的理由（§4.2：这是本出口的教学面）。
type liveExcluded struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// liveNextHop 是被排除件的运行期可达跳（model.class.php:117-121 的名字还原是确定的）。
type liveNextHop struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Via  string `json:"via"`
}

// liveInfo 是 members 响应的平级新段。数组字段一律非 nil（§3.1 空值口径）。
type liveInfo struct {
	// Class 是运行期真正被实例化的类名：router.class.php:1405 + 四级回退的第三级 ext<mod>Model
	// （main-verification.md §6 第 3 条实测本仓合并件声明的就是 class extimModel extends imModel）。
	Class string `json:"class"`
	// DeclaredIn 是生效声明所在文件（仓库相对路径）；order-unstable 态下为空串＝不冒充闭合。
	DeclaredIn string `json:"declaredIn"`
	// Line 是生效声明行（1 基，与 items[*].line 同口径）；DeclaredIn 为空时 0。
	Line int `json:"line"`
	// Basis 沿用 typed_refs.go:44-53 的既有六值（约定推定＝fail-open），不扩枚举。
	Basis string `json:"basis"`
	Rule  string `json:"rule"`
	// Confidence：high＝本出口闭合判定；medium＝有未建模分支（多 ext 件同方法、extensionLevel!=1）。
	Confidence string `json:"confidence"`
	// ExtensionLevel 取自 config（条 15）；解不出来时键省略（不把 0 当成"level 0"这个事实）。
	ExtensionLevel int `json:"extensionLevel,omitempty"`
	// MergedFrom 是深度 1 合并件里**实际贡献该成员声明**的那些文件。
	MergedFrom []string       `json:"mergedFrom"`
	Excluded   []liveExcluded `json:"excluded"`
	// NextHop 仅在被排除的 class/ 件确实由 loadExtension 可达时给（§4.2 末条）。
	NextHop *liveNextHop `json:"nextHop,omitempty"`
	// RuntimeArtifact/Present：tmp/model/<mod>.php 是运行期合并产物。本 fork 实测 im/user 缺失
	// （main-verification.md §3 弱点 2）⇒ 金标只能钉源码 ext 声明行，这个键是"别踩这个坑"的提示位。
	RuntimeArtifact        string `json:"runtimeArtifact"`
	RuntimeArtifactPresent bool   `json:"runtimeArtifactPresent"`
}

// liveFile 是线性扫过程中按路径形状归好类的一个索引文件。
type liveFile struct {
	uri  string
	abs  string // ToSlash 后的本地路径（由 URI 还原）
	fi   *index.FileIndex
	rest string // 相对 <modDir>/ext/model/ 的尾段
}

// memberLive 按 §4.1 的 loader 规则判定 (host, name) 的运行期生效声明。
// 返回 nil ＝ 本出口对这条查询无话可说（未开开关／非禅道模块树／R1 让位面／属性查询），
// 调用方据此省略整个 live 段，而不是给出一个错误的闭合声明。
func (s *Server) memberLive(host, needle, kind string, hits []memberHit) *liveInfo {
	host = strings.TrimSpace(host)
	if host == "" || needle == "" || kind == "property" {
		// 属性：无 class 声明的片段里 `public $x;` 不进索引（实测只有 function 条目被索引），
		// 结构判定无从下手 ⇒ 不猜。
		return nil
	}
	roots := s.liveRoots(host)
	if len(roots) == 0 {
		return nil
	}
	// 宿主形状门（R1 §3.2 判据 2 的同一判据，不另立）：合并视图须同时含 `__get` 与 `loadModel`
	// ＝ ZenTaoPHP baseObject 系。挡住"有 __get 但语义完全不同"的其它框架（Think\Model 无 loadModel），
	// 免得本出口在非禅道树上凭目录同名就宣布"运行期生效声明"。
	if !liveZentaoShape(s.ws, roots) {
		return nil
	}
	// 模块目录由宿主声明文件的**路径结构**还原；多个同名宿主落到不同模块＝二义，不猜。
	modDir, mod := "", ""
	for _, root := range roots {
		d, m := liveModuleOf(root.URI)
		if d == "" {
			continue
		}
		if modDir != "" && modDir != d {
			return nil
		}
		modDir, mod = d, m
	}
	if modDir == "" {
		return nil
	}
	// R1 §3.2 判据 4/5 的对应面（§7.2 N8，判据沿用不重写）：
	//   判据 5——拿不到宿主类身体文本就无法证明"没让位" ⇒ 不产出 live；
	//   判据 4——宿主类身体内存在 `$this-><prop> =` 文本赋值 ⇒ 运行期 property_exists 转真、
	//             __get 不再触发，合并类压根不会被实例化 ⇒ 同样不产出 live。
	if !s.liveNoYield(roots, mod) {
		return nil
	}

	extRoot := modDir + "/ext/model/"
	artifact := "tmp/model/" + mod + ".php"
	var participants, classFiles, hookFiles []liveFile
	var artifactURI, artifactAbs string
	// config 候选可能有多份（多根仓）：s.ws.Files 是 map，取"字典序最小的那条"保证逐次同答。
	var cfgs []liveFile
	for uri, fi := range s.ws.Files {
		abs := filepath.ToSlash(uriToAbsPath(uri))
		if abs == "" {
			continue
		}
		if strings.HasPrefix(abs, extRoot) {
			rest := abs[len(extRoot):]
			lf := liveFile{uri: uri, abs: abs, fi: fi, rest: rest}
			if !strings.HasSuffix(rest, ".php") {
				continue
			}
			switch {
			case !strings.Contains(rest, "/"):
				// 深度 1：helper::ls($modelExtPath,'.php') 枚举到的就是这些（条 10）。
				participants = append(participants, lf)
			case strings.HasPrefix(rest, "class/"):
				// 深度 2 的 class/：不参与合并，但由 loadExtension 二跳载入（条 14）。
				classFiles = append(classFiles, lf)
			case strings.HasPrefix(rest, "hook/") && strings.Count(rest, "/") == 1 && isLiveHookName(rest):
				// hook/ 的直接子件才枚举得到（条 9 的非递归 glob + 条 10 的 hook 分支）。
				hookFiles = append(hookFiles, lf)
			}
			continue
		}
		if strings.HasSuffix(abs, "/"+artifact) && (artifactAbs == "" || abs < artifactAbs) {
			artifactURI, artifactAbs = uri, abs
		}
		if strings.HasSuffix(abs, "/config/config.php") ||
			(s.root != "" && abs == filepath.ToSlash(s.root)+"/config.php") {
			cfgs = append(cfgs, liveFile{uri: uri, abs: abs, fi: fi})
		}
	}
	byPath := func(list []liveFile) []liveFile {
		sort.SliceStable(list, func(i, j int) bool { return list[i].abs < list[j].abs })
		return list
	}
	// helper::ls = glob(...)，PHP 未承诺返回序；本出口按字典序枚举，多件同方法时降级并列出全部候选。
	participants, classFiles, hookFiles = byPath(participants), byPath(classFiles), byPath(hookFiles)
	cfgs = byPath(cfgs)
	cfgURI := ""
	if len(cfgs) > 0 {
		cfgURI = cfgs[0].uri
	}

	// 1) 深度 1 合并件里对该成员的声明——§2.2 的缺口正在这：无 class 声明的片段挂不到宿主上。
	var cands []liveDecl
	for _, f := range participants {
		for _, e := range f.fi.Entries {
			if e.Synthetic || !liveKindMatch(e.Kind) || !strings.EqualFold(e.Name, needle) {
				continue
			}
			pos := s.bytePos(e.URI, e.NameStart)
			cands = append(cands, liveDecl{uri: e.URI, file: s.relPath(e.URI), line: pos.Line + 1})
		}
	}
	// 2) 宿主族内（含宿主类本身）的同名声明＝被合并覆盖的那批。坐标取自 items 已算好的行，
	//    不重复读盘（members 的 needle 是子串匹配，这里要整名相等）。
	//    **排除运行期合并产物 tmp/model/<mod>.php**：它是 router::setModelFile 拼出来的**派生物**
	//    （条 11/12），把它当"被覆盖的源码声明"是自指（金标口径同样只取源码声明行，
	//    main-verification.md §3 弱点 2）。它是否存在由 runtimeArtifactPresent 单独报。
	var base []liveExcluded
	seen := map[string]bool{}
	for i := range hits {
		it := hits[i].item
		if !liveKindMatch(it.Kind) || !strings.EqualFold(it.Name, needle) {
			continue
		}
		if hits[i].fi != nil && strings.HasSuffix(filepath.ToSlash(uriToAbsPath(hits[i].fi.URI)), "/"+artifact) {
			continue
		}
		key := fmt.Sprintf("%s:%s:%d", it.File, it.Kind, it.Line)
		if seen[key] {
			continue
		}
		seen[key] = true
		base = append(base, liveExcluded{File: it.File, Line: it.Line})
	}
	// 3) class/ 件：不进合并集，但要教给读者"它不是死码"（条 14 + §4.2 nextHop）。
	var classExcl []liveExcluded
	var hop *liveNextHop
	for _, f := range classFiles {
		line, cls := 0, false
		for _, e := range f.fi.Entries {
			if e.Kind == "class" {
				cls = true
			}
			if line == 0 && !e.Synthetic && liveKindMatch(e.Kind) && strings.EqualFold(e.Name, needle) {
				line = s.bytePos(e.URI, e.NameStart).Line + 1
			}
		}
		if line == 0 {
			continue // 没声明该成员＝不是候选，塞进 excluded 只会把教学面变噪音面
		}
		classExcl = append(classExcl, liveExcluded{File: s.relPath(f.uri), Line: line, Reason: liveReasonNotMergedClass})
		if hop == nil && cls {
			ext := extNameOf(f.abs)
			if s.liveForwarded(f, ext, mod, cands) {
				hop = &liveNextHop{File: s.relPath(f.uri), Line: line, Via: "loadExtension('" + ext + "')"}
			}
		}
	}
	// 4) hook/ 件：按文件名取方法名（条 13），只改方法体 ⇒ 永不成为 declaredIn。
	var hookExcl []liveExcluded
	for _, f := range hookFiles {
		meth := strings.SplitN(filepath.Base(f.abs), ".", 2)[0]
		if !strings.EqualFold(meth, needle) {
			continue // 该 hook 针对别的方法，与本次查询的成员无关
		}
		// method_exists($tmpModelClass,$method) 的结构对应面：合并类里有没有这个方法可插？
		// 来源＝深度 1 合并件声明 ∪ 宿主族声明。都没有 ⇒ 整件跳过（§7.2 N2 的 hook-inert）。
		reason := liveReasonHookInert
		if len(cands) > 0 || len(base) > 0 {
			reason = liveReasonHookBody
		}
		hookExcl = append(hookExcl, liveExcluded{File: s.relPath(f.uri), Line: s.liveHookAnchor(f, meth), Reason: reason})
	}
	if len(cands) == 0 && len(base) == 0 && len(classExcl) == 0 && len(hookExcl) == 0 {
		return nil // 这条查询在该模块树里没有任何可判定事实
	}
	// 同一条声明可能既在宿主族里（被覆盖）又在 class/ 件里（不参与合并）——
	// 后者已由 classExcl 给出更精确的理由，这里去掉重复项，excluded 不出现同坐标双条目。
	if len(classExcl) > 0 {
		drop := map[string]bool{}
		for _, c := range classExcl {
			drop[fmt.Sprintf("%s:%d", c.File, c.Line)] = true
		}
		kept := base[:0]
		for _, b := range base {
			if !drop[fmt.Sprintf("%s:%d", b.File, b.Line)] {
				kept = append(kept, b)
			}
		}
		base = kept
	}

	live := &liveInfo{
		Class:                  "ext" + mod + "Model",
		Basis:                  basisFailOpen, // 约定推定；枚举不扩，理由见文件头
		Rule:                   liveRuleZentaoMerge,
		Confidence:             "high",
		MergedFrom:             []string{},
		Excluded:               []liveExcluded{},
		RuntimeArtifact:        artifact,
		RuntimeArtifactPresent: artifactURI != "",
	}
	if artifactURI != "" {
		live.RuntimeArtifact = s.relPath(artifactURI)
	}
	if lvl, has := s.liveExtensionLevel(cfgURI); has {
		live.ExtensionLevel = lvl
		if lvl != 1 {
			// 条 8：extensionLevel!=1 时站点层路径也参与合并，本出口不建模（spec §10-4）⇒ 降置信。
			live.Confidence = "medium"
		}
	}
	switch {
	case len(cands) > 1:
		// 同方法命中多个 ext 件：语言层没承诺 glob 序 ⇒ 不选一条冒充闭合，列全部候选。
		live.Confidence = "medium"
		for _, d := range cands {
			live.MergedFrom = append(live.MergedFrom, d.file)
			live.Excluded = append(live.Excluded, liveExcluded{File: d.file, Line: d.line, Reason: liveReasonOrderUnstable})
		}
		for _, b := range base {
			b.Reason = liveReasonOverridden
			live.Excluded = append(live.Excluded, b)
		}
	case len(cands) == 1:
		live.DeclaredIn = cands[0].file
		live.Line = cands[0].line
		live.MergedFrom = append(live.MergedFrom, cands[0].file)
		for _, b := range base {
			b.Reason = liveReasonOverridden
			live.Excluded = append(live.Excluded, b)
		}
	default:
		// 无合并件声明 ⇒ 活着的仍是宿主族声明。只有唯一声明才敢钉 declaredIn；
		// 多条族内声明属继承解析（不是本出口的判据）⇒ 留空、降置信、原样列出。
		if len(base) == 1 {
			live.DeclaredIn = base[0].File
			live.Line = base[0].Line
		} else if len(base) > 1 {
			live.Confidence = "medium"
			for _, b := range base {
				b.Reason = liveReasonOverridden
				live.Excluded = append(live.Excluded, b)
			}
		}
	}
	live.Excluded = append(live.Excluded, classExcl...)
	live.Excluded = append(live.Excluded, hookExcl...)
	sort.SliceStable(live.Excluded, func(i, j int) bool {
		if live.Excluded[i].File != live.Excluded[j].File {
			return live.Excluded[i].File < live.Excluded[j].File
		}
		if live.Excluded[i].Line != live.Excluded[j].Line {
			return live.Excluded[i].Line < live.Excluded[j].Line
		}
		return live.Excluded[i].Reason < live.Excluded[j].Reason
	})
	live.NextHop = hop
	return live
}

// liveDecl 是合并件里的一条声明候选（内部结构，不出现在响应里）。
type liveDecl struct {
	uri  string
	file string
	line int
}

// liveZentaoShape 复刻 docs/spec-r1-model-prop-injection.md §3.2 判据 2 的宿主形状门
// （实现同 internal/semantic/receiver.go:767 hasViewMethod 的口径，那边是包内私有）：
// 继承合并视图里必须同时有 `__get` 与 `loadModel`，才是 ZenTaoPHP baseObject 系。
func liveZentaoShape(w *index.Workspace, roots []*index.ClassInfo) bool {
	for _, root := range roots {
		v := w.Merge(nil, root)
		if v == nil {
			return false
		}
		var get, load bool
		for _, m := range v.Methods {
			switch m.Name {
			case "__get":
				get = true
			case "loadModel":
				load = true
			}
		}
		if !get || !load {
			return false
		}
	}
	return true
}

// liveRoots 解析 host 参数的根类集合，口径与 hostFamily 一致（members.go:195 的三条）：
// 限定名精确匹配、纯短名取同名类全集、指名查无此类回空。
func (s *Server) liveRoots(host string) []*index.ClassInfo {
	if ci := s.ws.LookupClass(host); ci != nil {
		return []*index.ClassInfo{ci}
	}
	if strings.Contains(host, `\`) || strings.Contains(host, "/") {
		return nil
	}
	var out []*index.ClassInfo
	short := shortOf(host)
	for _, ci := range s.ws.AllClasses() {
		if shortOf(ci.Qualified) == short {
			out = append(out, ci)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Qualified < out[j].Qualified })
	return out
}

// liveModuleOf 由宿主声明文件的路径结构还原模块目录与模块名（条 3/4/8/10）：
//
//	<root>/module/<mod>/model.php        → (<root>/module/<mod>, <mod>)
//	<root>/module/<mod>/ext/model/**.php → (<root>/module/<mod>, <mod>)
//
// 只认这两种形状：getModulePath 拼的就是 module/<mod>/（条 3/4），setModelFile 的 $modelExtPath
// 是它的 ext/model/ 子目录（条 10）。形状不符（legacy-cms 的 app/…/Model/、扁平 fixture 目录）
// 返回空 ⇒ 本出口对该查询不给结论，不做词面猜测。
func liveModuleOf(uri string) (dir, mod string) {
	p := filepath.ToSlash(uriToAbsPath(uri))
	if p == "" {
		return "", ""
	}
	segs := strings.Split(p, "/")
	for i := 1; i+2 < len(segs); i++ {
		if segs[i] != "module" || !isLiveIdent(segs[i+1]) {
			continue
		}
		// module/<mod>/model.php —— modelByGuess 的 file_exists 门（条 3）。
		if i+2 == len(segs)-1 && segs[i+2] == "model.php" {
			return strings.Join(segs[:i+2], "/"), strings.ToLower(segs[i+1])
		}
		// module/<mod>/ext/model/**.php —— getModuleExtPath 给的扩展目录（条 8/10）。
		if i+2 < len(segs)-1 && segs[i+2] == "ext" && segs[i+3] == "model" {
			return strings.Join(segs[:i+2], "/"), strings.ToLower(segs[i+1])
		}
	}
	return "", ""
}

// liveNoYield 实现 R1 §3.2 判据 4/5 在本出口的对应面：true＝可以让位判定继续，false＝不产出 live。
// 每个根类都要能定位到"自身文件里的 class 声明区间 + 可读源码"（判据 5），
// 且类体窗口内不存在 `$this-><prop> =` 文本赋值（判据 4，prop＝模块名，小写化来自条 4）。
func (s *Server) liveNoYield(roots []*index.ClassInfo, prop string) bool {
	for _, root := range roots {
		fi := s.ws.Files[root.URI]
		src := s.docBytes(root.URI, s.docs[root.URI])
		if fi == nil || len(src) == 0 {
			return false
		}
		lo, hi := -1, -1
		for _, e := range fi.Entries {
			if e.Kind == "class" && e.Qualified == root.Qualified {
				lo, hi = e.StartByte, e.EndByte
				break
			}
		}
		if lo < 0 || hi <= lo || hi > len(src) {
			return false // 类体不可定位＝让位不可证（判据 5）
		}
		if livePropAssigned(src[lo:hi], prop) {
			return false
		}
	}
	return true
}

// livePropAssigned 复刻 internal/semantic/receiver.go:872 thisPropAssigned 的判据
// （docs/spec-r1-model-prop-injection.md §3.2 判据 4，原样沿用不另立）：
// 出现 `$this-><prop>` 紧跟 `=` 即让位——排除 == 与 =>，prop 右侧不得是标识符字节
// （防 `$this->taskId =` 误伤 `task`）。字符串/注释里的命中按保守让位处理（同 R1）。
func livePropAssigned(win []byte, prop string) bool {
	if prop == "" || !isLiveIdent(prop) {
		return false
	}
	needle := []byte("$this->" + prop)
	for i := 0; i+len(needle) <= len(win); {
		k := bytes.Index(win[i:], needle)
		if k < 0 {
			return false
		}
		p := i + k + len(needle)
		i = p
		if p < len(win) && isLiveIdentByte(win[p]) {
			continue
		}
		q := p
		for q < len(win) && (win[q] == ' ' || win[q] == '\t' || win[q] == '\n' || win[q] == '\r') {
			q++
		}
		if q < len(win) && win[q] == '=' && (q+1 >= len(win) || (win[q+1] != '=' && win[q+1] != '>')) {
			return true
		}
	}
	return false
}

func isLiveIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isLiveIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 0 && s[i] >= '0' && s[i] <= '9' {
			return false
		}
		if !isLiveIdentByte(s[i]) {
			return false
		}
	}
	return true
}

// liveKindMatch 成员声明的 kind 口径：合并片段里的顶层 `public function` 在索引里是
// function 条目（无 class 声明 ⇒ 挂不到宿主上，这正是 §2.2 缺口的机理），类体内是 method。
func liveKindMatch(kind string) bool {
	return kind == "method" || kind == "function"
}

// isLiveHookName 认 `<meth>.<x>.php` 的形状（mergeModelHookFiles 用 explode('.',$fileName) 取方法名）。
// 段数不足（xuanxuan.php、feishu.php）就不是 hook 件。
func isLiveHookName(p string) bool {
	stem := strings.TrimSuffix(filepath.Base(p), ".php")
	i := strings.Index(stem, ".")
	return i > 0 && i < len(stem)-1
}

// liveHookAnchor 给 hook 件一个稳定坐标：合并规则按文件名取方法、往方法体第一个 { 之后插入，
// 文件本身没有声明行 ⇒ 有 function 条目就钉它，否则钉第 1 行（1 基）。
func (s *Server) liveHookAnchor(f liveFile, meth string) int {
	for _, e := range f.fi.Entries {
		if strings.EqualFold(e.Name, meth) || strings.EqualFold(e.Name, "$"+meth) {
			return s.bytePos(e.URI, e.NameStart).Line + 1
		}
	}
	return 1
}

// extNameOf 由 class/<ext>.class.php 还原扩展名原文（model.class.php:117-118 路径拼法的逆运算）。
func extNameOf(p string) string {
	base := filepath.Base(p)
	return strings.TrimSuffix(strings.TrimSuffix(base, ".class.php"), ".php")
}

// liveForwarded 判定被排除的 class/ 件是否真的可达（§4.2 nextHop 的门槛）：
//  1. 文件里声明的类名必须等于 model.class.php:121 的还原值 `<ext>.ucfirst(<mod>)`
//     （PHP 类名大小写不敏感，故按小写比）；
//  2. 有生效声明时，其所在片段文件的文本里要出现 loadExtension('<ext>')（条 14 的转发器形状）。
//     没有生效声明（宿主本身就是 class/ 件）时只校验 1。
func (s *Server) liveForwarded(f liveFile, ext, mod string, cands []liveDecl) bool {
	if ext == "" || mod == "" {
		return false
	}
	want := strings.ToLower(ext + strings.ToUpper(mod[:1]) + mod[1:])
	declared := false
	for _, e := range f.fi.Entries {
		if e.Kind == "class" && strings.ToLower(shortOf(e.Qualified)) == want {
			declared = true
			break
		}
	}
	if !declared {
		return false
	}
	if len(cands) == 0 {
		return true
	}
	for _, d := range cands {
		src := s.docBytes(d.uri, s.docs[d.uri])
		if len(src) == 0 {
			continue
		}
		if bytes.Contains(src, []byte("loadExtension('"+ext+"')")) ||
			bytes.Contains(src, []byte(`loadExtension("`+ext+`")`)) {
			return true
		}
	}
	return false
}

// liveExtensionLevel 读 config 里的 extensionLevel（条 15：本 fork 实存路径是 config/config.php）。
// 解不出来回 has=false ⇒ 响应省略该键，不把"没取证"写成"level 0"。
func (s *Server) liveExtensionLevel(uri string) (int, bool) {
	if uri == "" {
		return 0, false
	}
	src := s.docBytes(uri, s.docs[uri])
	if len(src) == 0 {
		return 0, false
	}
	i := bytes.Index(src, []byte("extensionLevel"))
	if i < 0 {
		return 0, false
	}
	rest := src[i+len("extensionLevel"):]
	j := bytes.IndexAny(rest, "0123456789")
	if j < 0 || j > 16 {
		return 0, false
	}
	n := 0
	for k := j; k < len(rest); k++ {
		if rest[k] < '0' || rest[k] > '9' {
			break
		}
		n = n*10 + int(rest[k]-'0')
	}
	return n, true
}
