<?php
// —— 禅道式"表名常量"归属 fixture（$/phpls/table 的 consts 段专用）——
// 表归属不走 model 的 `$tableName` 字面量，而是 `define('TABLE_X', 前缀拼接)` + `$this->dao->from(TABLE_X)`。
// 消费方：internal/lsp/table_consts_test.go（正控＝占位/后缀/字面三形命中，
// 负控＝runtime/not_table/注释/heredoc/邻居名/串内文本一律不进）。
// 名字与表名一律带 ZTOWN 词段，且不用既有 cases.json 查询过的表名
// （zt_own_*、zt_site_*、group、story 之外的裸名），避免共享 fixture 语料把既有用例翻红。

class ZtConstOwnStory
{
    public $dao;

    public function ztOwnFetch()
    {
        return $this->dao->from(TABLE_ZTOWN_STORY)->where('ztownflag = 1')->fetchAll();
    }

    public function ztOwnWrite($rows)
    {
        $this->dao->update(TABLE_ZTOWN_STORY)->set('ztownflag = 2')->exec();
        $this->dao->insert(TABLE_ZTOWN_STORY, $rows)->exec();
        return $this->other->from(TABLE_ZTOWN_STORY)->count();
    }

    public function ztOwnDecoys()
    {
        $hint = '$this->dao->from(TABLE_ZTOWN_STORY)';
        // $this->dao->from(TABLE_ZTOWN_STORY);
        /* $this->dao->update(TABLE_ZTOWN_STORY); */
        return $hint;
    }

    public function ztOwnNotTableCall()
    {
        return $this->dao->where(TABLE_ZTOWN_STORY)->fetchAll();
    }
}

class ZtConstOwnReader
{
    public $dao;

    public function ztOwnReadUser()
    {
        return $this->dao->select()->from(TABLE_ZTOWN_USER)->fetchAll();
    }

    public function ztOwnHeredoc()
    {
        $sql = <<<'SQL'
            define('TABLE_ZTOWN_HEREDOC', '`ztownheredoc`');
            $this->dao->from(TABLE_ZTOWN_STORY);
SQL;
        return $sql;
    }
}

define('TABLE_ZTOWN_STORY', '`' . $config->db->prefix . 'story`');
define('TABLE_ZTOWN_STORY_ALT', '`' . $config->db->prefix . 'story`');
define('TABLE_ZTOWN_STORY2', '`' . $config->db->prefix . 'story2`');
define('TABLE_ZTOWN_USER', '`zt_const_user`');
define('TABLE_ZTOWN_LOG', '`' . $config->db->prefix . 'ztownlog`');
define('TABLE_ZTOWN_RUNTIME', '`' . $config->db->name . 'story`');
define('TABLE_ZTOWN_DBPREFIX', '`' . $dbprefix . 'ztownplain`');
define('TABLE_ZTOWN_NOT', 'not a table');
// define('TABLE_ZTOWN_DEAD', '`' . $config->db->prefix . 'ztowndead`');
/* define('TABLE_ZTOWN_DEAD2', '`ztowndead2`'); */
