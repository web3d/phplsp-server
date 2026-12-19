<?php
// testdata/fixtures/memberhost1.php —— 跨命名空间同名类（其一），钉 spec-agent-protocol-extensions §3.8 R1。
// 短名宿主 `MDdup` 必须覆盖两个命名空间的家族，限定名宿主必须只命中自己那一个；
// 旧实现在 AllClasses()（Go map）上 first-match，同题不同答。

namespace Acme\HostOne;

class MDdup
{
    public function mdHostProbe($x)
    {
        return 'one';
    }
}

class MDOneCaller
{
    public function go()
    {
        $o = new MDdup();
        return $o->mdHostProbe(1);
    }
}
