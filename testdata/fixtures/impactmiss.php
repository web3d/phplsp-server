<?php
// docs/spec-round8-axis.md §5「policy 卷实测 miss 四类」的出口回归靶（$/phpls/impact）。
// 命名纪律见 spec-table-usage-sites.md §5.1：类名/表串/列名一律 ZtIcMiss / ic_miss_ 专属前缀，
// 与 impactcol.php（列名 ic_stat）零碰撞——impactcol.php 的行号是既有用例的断言锚，
// 所以四类新靶必须另立文件。本文件的行号同样是 cases.json（impact-miss-*）的断言锚。
//
// 四类形态逐条对齐冻结金标 order/status 的 5 条 missing（同一把尺 tol=2）：
//   类 1 FQN 直构    ：`(new \A\B\C())->verb([...])` / `$m = (new \A\B\C);`（多段前导反斜杠）
//   类 2 子查询 rawsql：列在 `from <主表> … (<子查询 from 别表>)` 串里，句柄是**形参**
//   类 3 跨行窗口    ：串行/赋值行与消费行的距离越过现有窗口（含对齐空格赋值形）
//   类 4 链首行      ：链首行有列字面量、链上更晚的一环消费了来源不明变量

class ZtIcMissHost
{
    protected $tableName = 'zt_ic_miss';

    public function where($c)
    {
        return $this;
    }

    public function field($c)
    {
        return $this;
    }

    public function select($c = null)
    {
        return [];
    }

    public function find($id)
    {
        return [];
    }

    public function query($s)
    {
        return [];
    }

    public function buildMissWhere()
    {
        return ['ic_miss_col' => 97];
    }
}

class ZtIcMissOrder extends ZtIcMissHost
{
}

// 四类刻意放在**非宿主类**里：所在类属宿主这条退路被堵死，
// 出口只能靠句柄字面量或 SQL 自身点名表名（对应金标的 P1/P3 形）。
class ZtIcMissForeign
{
    // —— 类 1：FQN 直构 ——
    // 正向锚：括号 + 构造括号 + 多段前导反斜杠 ⇒ 落点 :61
    public function missFqnParens()
    {
        return (new \ZtIcMiss\Model\ZtIcMissOrder())->where(['ic_miss_col' => 11])->select();
    }

    // 类 1 主形：外层括号包住的 `(new \A\B\C)`（无构造括号）赋给变量后消费
    // ⇒ 落点 :68（金标 ClaimController.php:156 同形）
    public function missFqnParenAssign()
    {
        $pm = (new \ZtIcMiss\Model\ZtIcMissOrder);
        return $pm->field('id, sn, ic_miss_col')->select();
    }

    // 类 1 副形：`$m = new \A\B\C;`（无外层括号、无构造括号）⇒ 落点 :75
    public function missFqnBareAssign()
    {
        $m = new \ZtIcMiss\Model\ZtIcMissOrder;
        return $m->where(['ic_miss_col' => 12])->select();
    }

    // 类 1 负控：FQN 指向**别的表**（ZtIcMissLog）⇒ 句柄不点名本表，:82 一律不收。
    // 同一次查询里 :61 必须可见，否则这条 notContains 是白给的（AB-PROTOCOL 第 10 条）。
    public function missFqnOtherTable()
    {
        return (new \ZtIcMiss\Model\ZtIcMissLog())->where(['ic_miss_col' => 13])->select();
    }

    // —— 类 2：子查询 rawsql ——
    // `$model` 是**形参**（本函数内没有 `$model =` 赋值锚）：归属只能由 SQL 自身点名。
    // 外层 `from zt_ic_miss` 是主表，子查询里的 `from zt_ic_miss_log` 是另一张表。
    // 金标落点＝串行 :91（Auser/Order.php:918 同形：串行→消费行距 7 行）
    public function missSubSql($model)
    {
        $sql = "select id from zt_ic_miss where ins_cnt>1 and ic_miss_col='a' and ins_cnt>(select count(*) from zt_ic_miss_log where sn=zt_ic_miss.sn and ic_miss_col='a')";
        if (is_array($model)) {
            $sql = $sql . " and id>0";
        }
        return $model->query($sql);
    }

    // 类 2 负控：列只在**子查询**里出现、外层 FROM 是别的表 ⇒ 不算本表位点（v9 FROM 口径）
    public function missSubSqlOtherOuter($model)
    {
        $sql = "select id from zt_ic_miss_log where cnt>(select count(*) from zt_ic_miss where ic_miss_col='b')";
        return $model->query($sql);
    }

    // —— 类 3：跨行窗口 ——
    // 3a 串行 :107 与消费行 :140 相距 33 行 > 现有 32 行回溯窗 ⇒ 落点应是串行 :107
    // 3b 句柄赋值 :108 用**对齐空格**（`$h    =`）——金标 RiskManagementLogic.php:148→175 同形
    public function missFarWindow($rows)
    {
        $sql = 'select id, ic_miss_col from zt_ic_miss where id > 0';
        $h    = new \ZtIcMiss\Model\ZtIcMissOrder();
        $n0 = 0;
        $n1 = 1;
        $n2 = 2;
        $n3 = 3;
        $n4 = 4;
        $n5 = 5;
        $n6 = 6;
        $n7 = 7;
        $n8 = 8;
        $n9 = 9;
        $na = 10;
        $nb = 11;
        $nc = 12;
        $nd = 13;
        $ne = 14;
        $nf = 15;
        $ng = 16;
        $nh = 17;
        $ni = 18;
        $nj = 19;
        $nk = 20;
        $nl = 21;
        $nm = 22;
        $nn = 23;
        $np = 24;
        $nq = 25;
        $nr = 26;
        $ns = 27;
        $nt = 28;
        $nu = 29;
        $nv = 30;
        $nw = 31;
        $nx = 32;
        return $h->query($sql);
    }

    // 类 3 正向锚（同一次查询里必须可见，防 notContains 恒真）：距离 1 行的常规串行 :143
    public function missNearRaw()
    {
        $sql = 'select id, ic_miss_col from zt_ic_miss where id > 0';
        return (new \ZtIcMiss\Model\ZtIcMissOrder())->query($sql);
    }

    // —— 类 4：链首行 ——
    // 链首 `(new \A\B\C)` 与列字面量都在 :151，同语句下一环 `->find($rows[0]['id'])` 在 :152
    // 首参是来源不明的变量（金标 ClaimController.php:156→157 同形）
    // ⇒ :151 仍必须是位点；:152 自己不得成为位点。
    public function missChainHead($rows)
    {
        $order = (new \ZtIcMiss\Model\ZtIcMissOrder)->field('id, sn, ic_miss_col')
            ->find($rows[0]['id']);
        return $order;
    }

    // 类 4 负控配对：整条语句里唯一的列名证据来自**来源不明变量** ⇒ 不收、只进 openTotal。
    public function missChainHeadOpen($rows, $w)
    {
        $o = new \ZtIcMiss\Model\ZtIcMissOrder();
        return $o->where($w)->field('id, sn');
    }
}

// 类 3/类 4 的合体形（金标 RiskManagementLogic.php:148→175 原样）：
// 一条长链里既有"列名在投影串上"（:187），又有"列名在谓词数组里"（:190），
// 末尾还有一个消费来源不明字符串的环（:192）。金标落点是**链首的投影行**。
class ZtIcMissLongChain
{
    public function missLongChain($agencyIds)
    {
        $orderModel    = new \ZtIcMiss\Model\ZtIcMissOrder();
        $tailSql = '(l.desc IS NULL OR l.desc NOT IN (' . implode(', ', $agencyIds) . '))';
        $q = $orderModel
            ->field('o.id, o.`ic_miss_col`, '
                  . 'o.created_time AS ct')
            ->where([
                'o.agency_id'   => $agencyIds,
                'o.ic_miss_col' => 90,
            ])
            ->where($tailSql)
            ->order('o.id ASC');
        return $q;
    }
}

// 类 3 的"假函数起点"形（金标 RiskManagementLogic.php:148→175 的静默根因）：
// 句柄赋值在 :203，其后一行 `array_map(function ($v) {`（:204）含 "function " 但**不是函数头**。
// 旧的 impactFuncStart 把窗口起点切在闭包行 ⇒ :203 的赋值回溯不到 ⇒ :207 静默丢失。
class ZtIcMissClosureBoundary
{
    public function missClosureBoundary($ids)
    {
        $handed    = new \ZtIcMiss\Model\ZtIcMissOrder();
        $joined = implode(',', array_map(function ($v) {
            return intval($v);
        }, $ids));
        return $handed->where(['id' => $joined, 'ic_miss_col' => 95])->select();
    }
}
