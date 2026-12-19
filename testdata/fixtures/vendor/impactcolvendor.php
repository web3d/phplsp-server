<?php
// 依赖域同表宿主（spec-request-side-filters §2 的 first 口径在 impact 上的复用，§11.1-Q3）。
// 它也声明 zt_ic_order，所以默认查询里必须可见且带 first=false；
// scope:"first" 时整条被隐藏——这条用例钉的是"impact 走 scope 通道而不是新键 firstParty"。

class ZtIcVendorOrder
{
    protected $tableName = 'zt_ic_order';

    public function where($cond)
    {
        return $this;
    }

    public function ztIcVendorProbe()
    {
        return $this->where(['ic_stat' => 31]);
    }
}
