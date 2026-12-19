<?php
// testdata/fixtures/memberhost2.php —— 跨命名空间同名类（其二），见 memberhost1.php 顶部说明。

namespace Acme\HostTwo;

class MDdup
{
    public function mdHostProbe($x)
    {
        return 'two';
    }
}

class MDTwoCaller
{
    public function go()
    {
        $o = new MDdup();
        return $o->mdHostProbe(2);
    }
}
