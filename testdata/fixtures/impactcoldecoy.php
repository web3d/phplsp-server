<?php
// 负控 N3（spec-impact-exit §7.2）：**别的表的同名列**。列名与主靶逐字相同（ic_stat），
// 唯一差别是宿主类声明的表名。查询 zt_ic_order 时本文件的任何行都不得出现在 sites[]；
// 把 impactBind 的表归属闸拆掉（改成一律收）这条用例当场翻红——这就是它的鉴别力来源。
// 刻意独立成文件：cases.json 的 notContains 直接点名 "impactcoldecoy.php"，不依赖行号。

class ZtIcCartModel
{
    protected $tableName = 'zt_ic_cart';

    public function where($cond)
    {
        return $this;
    }

    public function save($data)
    {
        return 1;
    }

    public function ztIcCartLiteral()
    {
        return $this->where(['ic_stat' => 21])->select();
    }

    public function ztIcCartInject()
    {
        $cw = [];
        $cw['ic_stat'] = 22;
        return $this->save($cw);
    }
}
