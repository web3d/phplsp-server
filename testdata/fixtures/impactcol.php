<?php
// docs/spec-impact-exit.md §7.1/§7.2 的回归靶（切片：$/phpls/impact 列位点出口）。
// 命名纪律见 spec-table-usage-sites.md §5.1：类名/方法名/表串/列名一律带 ZtIc / ic_ 专属前缀，
// 与既有 fixture 零碰撞；列名刻意用 ic_stat 而不是 status，免得别的用例按整词扫到本文件。
// 本文件的行号是断言的一部分（notContains 靠行号点名），增删行要同步改 cases.json。

class ZtIcBaseModel
{
    protected $tableName = 'zt_ic_order';

    public function where($cond)
    {
        return $this;
    }

    public function select($cond = null)
    {
        return $this;
    }

    public function field($cols)
    {
        return $this;
    }

    public function save($data)
    {
        return 1;
    }

    public function query($sql)
    {
        return [];
    }

    public function buildWhere()
    {
        return ['ic_stat' => 99];
    }
}

class ZtIcOrderModel extends ZtIcBaseModel
{
    // :39 列名就在落点行上 ⇒ form=literal、guard=literal
    public function ztIcProbeLiteral()
    {
        return $this->where(['ic_stat' => 2])->select();
    }

    // 注入形：:46 进袋，:47 消费 ⇒ form=inject:w@46、落点 47、guard=unconditional
    public function ztIcProbeInject()
    {
        $w = [];
        $w['ic_stat'] = 3;
        return $this->where($w)->select();
    }

    // array_merge 进袋 ⇒ via=array_merge
    public function ztIcProbeMerge()
    {
        $m = ['id' => 1];
        $m = array_merge($m, ['ic_stat' => 4]);
        return $this->where($m)->find();
    }

    // 整行数组进 SET ⇒ entry=write、kind=write
    public function ztIcProbeWrite()
    {
        $row = ['ic_stat' => 6];
        return $this->save($row);
    }

    // 投影：列名在 field() 串里 ⇒ form=proj
    public function ztIcProbeProj()
    {
        return $this->field('id,ic_stat')->select();
    }

    // 原生 SQL：列名在串内 ⇒ form=rawsql（query() 的串在本行）
    public function ztIcProbeRaw()
    {
        return $this->query('select `ic_stat` from zt_ic_order');
    }

    // 跨过程注入：进袋发生在 buildWhere() 里，本函数看不到 ⇒ 不收，只计 openTotal
    public function ztIcProbeOpen()
    {
        $o = $this->buildWhere();
        return $this->where($o)->select();
    }

    // 条件块内的消费 ⇒ guard=conditional（§5.2 的结构判定，不是词面猜的）
    public function ztIcProbeCond($flag)
    {
        $c = [];
        if ($flag) {
            $c['ic_stat'] = 7;
            return $this->where($c)->select();
        }
        return [];
    }

    // 宿主类的方法**操作别表句柄**：接收符不是 $this，Host 归属救不了它，必须拒收。
    // （第七轮取证的原话：precision 瓶颈在句柄级表绑定，不在文件级——文件级过滤只到 0.490。）
    public function ztIcProbeOtherHandle()
    {
        $cart = D('ZtIcCart');
        return $cart->where(['ic_stat' => 8])->select();
    }

    // $this->where(['ic_stat' => 1]) 整行被注释掉 ⇒ 不得产位点
    public function ztIcProbeCommented()
    {
        // $this->where(['ic_stat' => 1]);
        return [];
    }
}

// 追加在文件末尾（前面的行号是既有用例的断言锚，不能移位）。
// 两件事一起钉：
//  1. classFamily 的集合口径——`ZtIcSplitModel` 与 `ZtIcOrderModel` 是**表亲**（共享祖先 Base），
//     算进 Order 的家族就是 v1 那次 329 宿主的错形；
//  2. 表归属被子类**覆盖**时不算宿主：SplitModel 自己声明了 $tableName='zt_ic_split'，
//     它体内的 ic_stat 位点属 zt_ic_split 表，查 zt_ic_order 一律不收。
class ZtIcSplitModel extends ZtIcBaseModel
{
    protected $tableName = 'zt_ic_split';

    // :132 列名就在行上，但表被覆盖 ⇒ 不该出现在 zt_ic_order 的 sites[]
    public function ztIcProbeSplit()
    {
        return $this->where(['ic_stat' => 41])->select();
    }
}

// —— 规则 A/B/剪枝 的回归靶（建片实测得来的形状，必须钉住，否则改动会静默回退）——
class ZtIcRuleModel extends ZtIcBaseModel
{
    // 规则 A：动词与键分行 ⇒ 落点应是键行 :144，而不是动词行 :141
    public function ztIcRuleAMultiLine()
    {
        return $this->where([
            'id' => 7,
            'ic_stat' => 33,
        ])->select();
    }

    // 规则 B：SQL 串在更早行 ⇒ 落点应是**串行 :151**（金标 rawsql 同形，实测距离 18/24）
    public function ztIcRuleBRaw()
    {
        $sql = 'select id, `ic_stat` from zt_ic_order where id > 0';
        return $this->query($sql);
    }

    // 剪枝：`$row['ic_stat']` 是 PHP 侧下标读，不是进 SQL 的列位点 ⇒ 该窗内不得出现 :158
    public function ztIcPruneSubscript($row)
    {
        if ($row['ic_stat'] == 34) {
            return $this->where(['id' => $row['id']])->select();
        }
        return [];
    }
}
