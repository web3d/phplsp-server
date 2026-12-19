<?php
/**
 * 禅道形状 fixture：表名常量通道 → `$/phpls/impact` 列位点（internal/lsp/impact_zentao_test.go）。
 * 背景（testdata/agent/results/2026-12-18-crossrepo/README.md §2）：禅道的表归属走
 * `define('TABLE_STORY', '`' . $config->db->prefix . 'story`')` + `$this->dao->from(TABLE_STORY)`，
 * model 类没有 $tableName 字面量 ⇒ 既有 literal 通道（impactHostsFor）整轴失明。
 * 标识符一律带 impzt 前缀，避免与其它 fixture 互扰；改本文件必须同步测试行号锚与 cases.json。
 */

// —— config/zentaopms.php 同形：前缀运行期才知（prefixed 态），出口绝不凭空造 zt_ 名 ——
$config = new stdClass();
$config->db = new stdClass();
$config->db->prefix = 'zt_';
define('TABLE_IMPZT_STORY', '`' . $config->db->prefix . 'impztstory`');   // 命中通道：prefixed，logical=impztstory
define('TABLE_IMPZT_TASK', '`' . $config->db->prefix . 'impzttask`');     // 别表常量：同语句出现即拒
define('TABLE_IMPZTSTORY_LIVE', '`' . $prefix . $branch . 'impztstory`'); // runtime：名段直指被查表、值不可还原 ⇒ 永不命中

class impztBaseModel
{
    public $dao;
}

class impztStoryModel extends impztBaseModel
{
    // 正控 A（禅道主形：单行链 where('col')->eq(…)）→ :28
    public function fetchByTitle($title)
    {
        return $this->dao->select('*')->from(TABLE_IMPZT_STORY)->where('impzt_title')->eq($title)->fetchAll();
    }

    // 正控 B（单行数组 where 形）→ :34
    public function fetchByTitleArr($title)
    {
        return $this->dao->select('*')->from(TABLE_IMPZT_STORY)->where(array('impzt_title' => $title))->fetchAll();
    }

    // 正控 C（多行链：落点在 select 行，from() 在下一行，靠语句窗覆盖）→ :40
    public function fetchTitleById($id)
    {
        return $this->dao->select('id, impzt_title')
            ->from(TABLE_IMPZT_STORY)
            ->where('id')->eq($id)
            ->fetch();
    }

    // 正控 D（写形：update(常量) 与 data 分行，落点在 data 行）→ :49-51，落点 :50
    public function rename($id, $title)
    {
        return $this->dao->update(TABLE_IMPZT_STORY)
            ->data(array('impzt_title' => $title))
            ->where('id')->eq($id)->exec();
    }

    // 负控 A（同类同语句引用**别表常量**）⇒ 拒 → :57
    public function taskTitle()
    {
        return $this->dao->select('impzt_title')->from(TABLE_IMPZT_TASK)->fetch();
    }

    // 负控 B（**runtime 态**常量：名段指向被查表也不收）⇒ 拒 → :63
    public function liveTitle()
    {
        return $this->dao->select('impzt_title')->from(TABLE_IMPZTSTORY_LIVE)->fetch();
    }

    // 负控 C（整行注释：既不产列位点、也不产常量引用）→ :67
    // return $this->dao->select('impzt_title')->from(TABLE_IMPZT_STORY)->fetch();

    // 负控 D（引号串里的同形文本：不是代码态）⇒ 不得成为位点 → :72
    public function hint()
    {
        $hint = '$this->dao->select(\'impzt_title\')->from(TABLE_IMPZT_STORY)->fetch();';
        return $hint;
    }

    // 负控 E（本类内无 from(常量) 的裸链：接收符归因不到常量）⇒ 拒 → :79
    public function bareWhere($title)
    {
        return $this->dao->where(array('impzt_title' => $title))->fetchAll();
    }
}

// 负控 F（nowdoc 体：整段是文本）→ :85
$zentaoExample = <<<'TXT'
$this->dao->select('impzt_title')->from(TABLE_IMPZT_STORY)->fetchAll();
TXT;

// 负控 G（类外顶层代码：cs.Host="" ⇒ 归属闸不收；跨过程面另有 openTotal 承担）→ :91
function impztStandalone(impztBaseModel $m)
{
    return $m->dao->select('impzt_title')->from(TABLE_IMPZT_STORY)->fetchAll();
}
