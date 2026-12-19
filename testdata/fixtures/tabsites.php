<?php
// testdata/fixtures/tabsites.php —— 落表位点索引（docs/spec-table-usage-sites.md §5.1）的鉴别料。
// 命名纪律：类名一律 ZtSite*、方法名一律 ztSite*、表名串一律 zt_site_* 前缀、
// 命名空间 Acme\TabSites——与 36 个既有 fixture 的符号/整词零碰撞（两套 harness 全量自动载入）。
// 每个靶块对应 spec §5.2 的一条用例或 §6 的一条负控，删掉任一块必有用例/单测翻红。

namespace Acme\TabSites;

// sql-backtick 靶：反引号表位 + 同行 ORDER BY 陷阱 + sitesTotal=1（别名/排序二次捕获即红）。
class ZtSiteSql
{
    public function ztSiteReads()
    {
        $a = 'select id from `zt_site_alpha` where status=1 order by id desc';
        return $a;
    }

    public function ztSiteBeta()
    {
        $b = "select name from zt_site_beta b where b.id>0";
        $c = "delete from `zt_site_beta` where id=1";
        return [$b, $c];
    }
}

// factory-normalize 靶：M('ZtSiteEpsilon') 必须经 parse_name+strtolower 落 zt_site_epsilon。
class ZtSiteFactory
{
    public function ztSiteMake()
    {
        $g = M('zt_site_gamma')->where(['id' => 1])->find();
        $e = M('ZtSiteEpsilon')->select();
        return [$g, $e];
    }
}

// explicit-table 靶 + 运行期靶：字面量 ->table 入库；变量拼接与跨字面量缝合都不入。
function ztSiteDynTable()
{
    $prefix = 'cmf_';
    $z = M()->table('zt_site_zeta')->where('id=1')->find();
    $w = M()->table($prefix . ' zt_site_wat')->where('id=1')->find();
    $v = 'select * from `' . $prefix . 'zt_site_split` where 1';
    return [$z, $w, $v];
}

// heredoc-sql 靶 + SQL 行注释截断靶（-- 与 # 之后的内容不得产位点）。
class ZtSiteHeredoc
{
    public function ztSiteDdl()
    {
        $sql = <<<SQL
alter table  `zt_site_eta` add `tenant_id` bigint DEFAULT '1';
-- backfill `zt_site_dropped` set x=1;
# hash line `zt_site_hash` nope;
SQL;
        return $sql;
    }
}

// 常量不追靶（spec §7.2）：M(self::SITE) 不产位点，zt_site_const 查询必须 absent。
class ZtSiteConstTrap
{
    const SITE = 'zt_site_const';

    public function ztSiteUse()
    {
        return M(self::SITE)->select();
    }
}

// PHP 注释排除靶（comment-absent 用例 + 负控 M2）：注释里的工厂调用不算。
class ZtSiteComment
{
    // $x = M('zt_site_commented');
    /* $y = 'select id from `zt_site_blocked` where 1'; */
    public function ztSiteOk()
    {
        return M('zt_site_gamma')->count();
    }
}

// D 还原链靶：D('ZtSiteOrder') → 唯一 ZtSiteOrderModel → 祖先声明 zt_site_delta（basis=family）。
class ZtSiteOrderModel
{
    protected $tableName = 'zt_site_delta';
}

class ZtSiteD
{
    public function ztSiteFetch()
    {
        $d = D('ZtSiteOrder')->find();
        $h = D('Nope/ZtSiteGhost')->select();
        return [$d, $h];
    }
}

// sites 面的 1:N 与继承合成（unit 守，cases 不占预算）。
class ZtSiteDupA
{
    protected $tableName = 'zt_site_dup';
}

class ZtSiteDupB
{
    protected $tableName = 'zt_site_dup';
}

class ZtSiteDupChild extends ZtSiteDupA
{
}
?>
<script>
var ztSiteMsg = "copy from `zt_site_jsstr` style text";
</script>
<?php

// join 通道与反引号保留字靶（spec §1.3/§1.4 扩展，追加在尾部避免移动上面钉住的行号）：
class ZtSiteJoin
{
    public function ztSiteJoinForms($model)
    {
        $j = $model->join('`zt_site_join` j ON j.id=m.id')->select();
        $k = $model->join('on a=b')->join('right join zt_site_rj on 1')->select();
        return [$j, $k];
    }
}
class ZtSiteQuotedKw
{
    public function ztSiteQuoted()
    {
        $a = 'select amount from `group` where id>0 order by id desc';
        return $a;
    }
}
