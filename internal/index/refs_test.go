package index

import (
	"reflect"
	"testing"
)

// idx 建一个挂载到 w 的文件索引并写 postings（与 lsp.loadLight/loadFull 的调用序一致）。
func idx(t *testing.T, w *Workspace, uri, src string) *FileIndex {
	t.Helper()
	fi := NewFileIndex(uri)
	w.AddFile(fi)
	w.IndexRefs(fi, []byte(src))
	return fi
}

// TestIndexRefsCrossFileBuckets 写侧口径：同一词在不同文件各自成列。
func TestIndexRefsCrossFileBuckets(t *testing.T) {
	w := New()
	idx(t, w, "file:///a.php", "<?php\nclass Shared {}\n")
	idx(t, w, "file:///b.php", "<?php\nclass Shared {}\n")
	got := w.RunsOf("Shared")
	want := map[string][][2]int{
		"file:///a.php": {{12, 18}},
		"file:///b.php": {{12, 18}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RunsOf(Shared) = %v, want %v", got, want)
	}
}

// TestIndexRefsReindexIdempotent 是 warm 路径的前提：scanWorkspace 的命中分支对每个缓存文件
// 都要重跑一次 IndexRefs 重建 postings（postings 不落盘）。若不幂等，重启一次 postings 翻倍，
// references/rename 就会给出成倍的假命中。
func TestIndexRefsReindexIdempotent(t *testing.T) {
	w := New()
	src := "<?php\nclass Shared {}\n$x = new Shared();\n"
	fi := idx(t, w, "file:///a.php", src)
	first := w.RunsOf("Shared")["file:///a.php"]
	if len(first) != 2 {
		t.Fatalf("基线应 2 处，实得 %v", first)
	}
	w.IndexRefs(fi, []byte(src))
	w.IndexRefs(fi, []byte(src))
	if got := w.RunsOf("Shared")["file:///a.php"]; !reflect.DeepEqual(got, first) {
		t.Fatalf("重复 IndexRefs 后 postings 变化（应为幂等）：got=%v want=%v", got, first)
	}
}

// TestRemoveFilePurgesPostings 锁 RemoveFile 的剪枝：改内容热重载与目录剪除两条路径都靠它。
//
// 两层防护要分开看：RunsOf 干净还靠 uriByID[id]="" 屏蔽，所以只断言查询结果**不足以**
// 钉住 purgeRefs——把它删掉本测试仍会绿。真正会漏的是内存账：w.terms 里留着指向死文件的
// posting 与词键，而切片 D 的全部意义就是"删文件要能把词表收回来"，故同时断言 terms 长度。
func TestRemoveFilePurgesPostings(t *testing.T) {
	w := New()
	idx(t, w, "file:///a.php", "<?php\nclass Shared {}\n")
	idx(t, w, "file:///b.php", "<?php\n$x = new Shared();\n$uniqueToB = 1;\n")
	if n := len(w.terms); n < 3 {
		t.Fatalf("基线词表异常小 n=%d（uniqueToB/Shared/x 至少 3 词）", n)
	}

	w.RemoveFile("file:///b.php")
	if got := w.RunsOf("Shared"); len(got) != 1 || got["file:///a.php"] == nil {
		t.Fatalf("RemoveFile(b) 后残留：%v", got)
	}
	if _, leaked := w.idByURI["file:///b.php"]; leaked {
		t.Fatalf("idByURI 未回收")
	}
	if got := w.RunsOf("uniqueToB"); len(got) != 0 {
		t.Fatalf("b.php 专属词仍可查到：%v", got)
	}
	if _, ok := w.terms["uniqueToB"]; ok {
		t.Fatalf("内存账未平：purgeRefs 失效，b.php 的词桶留在 w.terms 里（terms=%d）", len(w.terms))
	}
	w.RemoveFile("file:///a.php")
	if got := w.RunsOf("Shared"); len(got) != 0 {
		t.Fatalf("最后一个持有者也删了，词桶应整体回收：%v", got)
	}
	if len(w.terms) != 0 {
		t.Fatalf("全部文件移除后词表未清空：%d 桶残留", len(w.terms))
	}
}

// TestIndexRefsSkipsCommentsAndStrings 点名倒排扫描的静默错判区：注释、`#` 行注释、
// `#[` 属性（不能当注释跳过）与引号串内的词。`IndexRefs` 的字节扫描与
// semantic.tokenSpans 是两份实现，等价测试只证明"当前语料一致"，边界要在这里单独钉。
func TestIndexRefsSkipsCommentsAndStrings(t *testing.T) {
	w := New()
	src := `<?php
// GhostLine 不算
# GhostHash 不算
/* GhostBlock
   GhostMulti 不算 */
$note = 'GhostStr 不算';
#[GhostAttr]
class Real {}
`
	fi := idx(t, w, "file:///g.php", src)
	for _, ghost := range []string{"GhostLine", "GhostHash", "GhostBlock", "GhostMulti", "GhostStr"} {
		if runs := w.RunsOf(ghost)["file:///g.php"]; len(runs) != 0 {
			t.Errorf("注释/字符串内的 %s 进了倒排：%v", ghost, runs)
		}
	}
	// `#[` 是属性不是注释：属性名要能命中（对应 docblock 读法修复 153796e 的同一口径）。
	if runs := w.RunsOf("GhostAttr")["file:///g.php"]; len(runs) != 1 {
		t.Errorf("#[GhostAttr] 被误当注释跳过：runs=%v", runs)
	}
	if runs := w.RunsOf("Real")["file:///g.php"]; len(runs) != 1 {
		t.Errorf("正常声明未命中：runs=%v", runs)
	}
	_ = fi
}

// TestPropRunsMergesDeclAndAccess 验证属性口径把 `$name` 声明与 `->name` 访问并成一条
// 去重有序列表（references/rename 一个成员名要同时命中两类写法）。
func TestPropRunsMergesDeclAndAccess(t *testing.T) {
	w := New()
	srcA := "<?php\nclass A { public $count; function f(){ return $this->count; } }\n"
	idx(t, w, "file:///a.php", srcA)
	got := w.PropRuns("count")["file:///a.php"]
	if len(got) != 2 {
		t.Fatalf("PropRuns(count) = %v，期望声明 + 访问两处", got)
	}
	if got[0][0] >= got[1][0] {
		t.Fatalf("PropRuns 未按起始字节升序：%v", got)
	}
	// 声明处写 `$count` 时同一起点不能出现两条（去重）。
	for i := range got {
		for j := i + 1; j < len(got); j++ {
			if got[i] == got[j] {
				t.Fatalf("PropRuns 出现重复区间：%v", got)
			}
		}
	}
}
