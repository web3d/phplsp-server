<?php
// testdata/fixtures/membersort.php —— 宿主排序口径（spec-agent-protocol-extensions §3.5）的鉴别料。
// 同名成员声明在两个宿主上，且**长名宿主先写**：不排序时索引顺序就是它先返回，
// 按宿主限定名字典序则 `Acme\Sort\SB` 必须在前。撤掉排序键 ⇒ TestMembersHostSortOrder 转红。

namespace Acme\Sort;

class VeryLongHostNameForSortProbe
{
    public function mdSortProbe($x)
    {
        return 'long';
    }
}

class SB
{
    public function mdSortProbe($x)
    {
        return 'short';
    }
}
