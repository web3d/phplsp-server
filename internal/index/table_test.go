package index

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/parser"
)

// TestTableIndexRoundTrip 是 spec-table-ownership-index §5.3 的第一条 unit，
// 也是 §5.1 "IDXVersion 不 bump 测不到" 里能救回的那一比特：
// 漏 json tag / 字段没进 ClassInfo 序列化，这里直接红。
// （"旧 v4 快照被拒绝"那半边 harness 断不出——每次现扫不落盘——靠 §5.1 人审 + 下面的版本闸门断言。）
func TestTableIndexRoundTrip(t *testing.T) {
	src := []byte(`<?php
namespace Acme\TableOwn;
class ZtTableBase
{
    protected $tableName = 'zt_own_base';
    protected $trueTableName = "cmf_zt_own_base";
}
class ZtTableEmpty
{
    protected $tableName = '';
}
class ZtTableNameTrap
{
    protected $name = 'zt_own_nameonly';
}
class ZtTableDupA
{
    protected $tableName = 'zt_own_dup';
}
class ZtTableDupB
{
    protected $tableName = 'zt_own_dup';
}
`)
	f, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	fi := BuildFile("file:///tmp/tableown_rt.php", f)
	w := New()
	w.AddFile(fi)

	ci := w.LookupClass("Acme\\TableOwn\\ZtTableBase")
	if ci == nil || ci.Table != "zt_own_base" || ci.TrueTable != "cmf_zt_own_base" {
		t.Fatalf("索引期提取未生效：ci=%+v", ci)
	}
	// 8 字节双引号形状与单引号同权（真实语料两种都有）。
	if empty := w.LookupClass("Acme\\TableOwn\\ZtTableEmpty"); empty == nil || empty.Table != "" {
		t.Fatalf("'' 必须等同未声明（§2.2），实得 %+v", empty)
	}
	// $name 不进索引（§1.2 反例的存储面）。
	if trap := w.LookupClass("Acme\\TableOwn\\ZtNameTrap"); trap != nil {
		t.Fatalf("类名写错，本断言会恒真：%v", trap)
	}
	if trap := w.LookupClass("Acme\\TableOwn\\ZtTableNameTrap"); trap == nil || trap.Table != "" || trap.TrueTable != "" {
		t.Fatalf("$name 被当成了表名收进索引： %+v", trap)
	}

	// byTable 计数自检（§8 第 1 步）：线性扫 AllClasses()，不落任何常驻结构。
	byTable := map[string]int{}
	for _, c := range w.AllClasses() {
		if c.Table != "" {
			byTable[c.Table]++
		}
	}
	if byTable["zt_own_dup"] != 2 { // 1:N 在"扫描"这一面成立，不在 ClassInfo 字段上（§2.2）
		t.Fatalf("byTable[zt_own_dup] = %d want 2", byTable["zt_own_dup"])
	}
	if _, ok := byTable[""]; ok {
		t.Fatal("空串进了 byTable 桶——它会成为查询面最热的键")
	}
	if len(byTable) != 2 {
		t.Fatalf("byTable 键数 = %d want 2（zt_own_base/zt_own_dup）：%v", len(byTable), byTable)
	}

	// Save → Load：字段必须活着穿过序列化。
	dir := t.TempDir()
	p := filepath.Join(dir, "idx.json")
	if err := w.Save(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"Table":"zt_own_base"`) {
		t.Fatalf("Table 字段没进快照序列化：漏 json 落位？%s", trunc(string(raw), 300))
	}
	w2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	rt := w2.LookupClass("Acme\\TableOwn\\ZtTableBase")
	if rt == nil || rt.Table != "zt_own_base" || rt.TrueTable != "cmf_zt_own_base" {
		t.Fatalf("round-trip 后表名丢失：%+v", rt)
	}

	// 版本闸门：本片改了索引内容，旧版本快照必须被拒（这正是 IDXVersion 4→5 的机制本体；
	// "忘了 bump"本身在本机 harness 里等价于测不到，§5.1 已登记）。
	var snap map[string]any
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if v, _ := snap["Version"].(float64); int(v) != IDXVersion || IDXVersion < 5 {
		t.Fatalf("快照版本 %v / IDXVersion=%d：v5（表归属字段）未生效", snap["Version"], IDXVersion)
	}
	stale := filepath.Join(dir, "stale.json")
	snap["Version"] = 4
	b, _ := json.Marshal(snap)
	if err := os.WriteFile(stale, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(stale); err == nil {
		t.Fatal("v4 旧快照被 Load 接受——warm 路径会静默回空表归属")
	}
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
