<?php
// testdata/fixtures/vendor/memberdep.php —— 依赖域条目，钉 spec-agent-protocol-extensions §3.4 的路径分段判定。
// 与一方 fixture 同 memberdisc.php 的成员名，用来证明 scope=first 真能筛掉 vendor 声明。

namespace Acme\VendorStub;

class MDVendorOrder
{
    public function mdProbeMember($x)
    {
        return 'vendor';
    }
}
