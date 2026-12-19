<?php
// testdata/fixtures/tableown.php —— 表名→宿主模型归属索引（docs/spec-table-ownership-index §5.1）的鉴别料。
// 命名纪律：类名一律 ZtTable*、方法名一律 ztOwn*、表名串一律 zt_own_*/cmf_* 前缀，
// 与 36 个既有 fixture 的符号/整词零碰撞（两套 harness 全量自动载入本目录，重名即变色）。
// 每张"靶"对应 spec §5.2/§6 的一条用例或负控，删掉任一块必有用例翻红。

namespace Acme\TableOwn;

// 真主：两个字段都声明，且方法体里有局部赋值、类体尾部有注释声明——
// table-exit-declaring-class 与 table-local-var-not-indexed 共用这个宿主：
// 提取若从"扫源码文本"实现（负控 naiveTableScan），'zt_own_base' 会被后写的
// 'zt_own_local'/'zt_own_commented' 覆盖，table-exit-declaring-class 先红。
class ZtTableBase
{
    protected $tableName = 'zt_own_base';
    protected $trueTableName = 'cmf_zt_own_base';

    public function ztOwnRow()
    {
        $tableName = 'zt_own_local'; // §1.4 禅道 control.php:74 形状：方法体局部变量，不是归属
        return $tableName;
    }

    // protected $tableName = 'zt_own_commented'; // §1.4 禅道 control.php:28 形状：注释行，不是归属
}

// 继承面（§1.5 T4 结构）：不重声明 $tableName——索引必须保持 ci.Table==""（§2.2 不物化），
// 由 $/phpls/table 的 withFamily 在查询期展开。TestTableQueryFamilyExpansion 钉这两半边。
class ZtTableChild extends ZtTableBase
{
}

// 调用侧锚点（§5.3 TestHoverTableKeyOnlyWithDecl）：接收者短名是 Child、声明宿主是 Base，
// _phpls.table 必须取**声明宿主**的字面量。
class ZtTableCaller
{
    public function ztOwnCall()
    {
        $c = new ZtTableChild();
        return $c->ztOwnRow();
    }
}

// 1:N 正面对撞（§1.3 legacy-cms auth_group_access）：实现若写单值 map / 命中即 break，
// table-exit-1n-collision 的 exactCount=2 红。
class ZtTableDupA
{
    protected $tableName = 'zt_own_dup';
}

class ZtTableDupB
{
    protected $tableName = 'zt_own_dup';
}

// $name 陷阱（§1.2 Agency 反例）：ThinkPHP 的 $name 常写类名/驼峰，与真实表名无逆映射。
// 有人"顺手把 $name 也收进来" ⇒ table-name-prop-not-indexed 红。
class ZtTableNameTrap
{
    protected $name = 'zt_own_nameonly';
}

// 框架基类形状（§1.3 Think/Model.php:124/129）：声明为 '' 等于没声明。
class ZtTableEmpty
{
    protected $tableName = '';
    protected $trueTableName = '';
}
