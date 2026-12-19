<?php
// testdata/fixtures/vendor/memberscopedep.php —— 依赖域里的**调用点**（docs/spec-request-side-filters.md §5.1 前置 2）。
// 放在 vendor/ 子目录 ⇒ isDependencyURI 按路径分段判为依赖域（与 §3.4 的 vendor/memberdep.php 同法）。
// 文件名刻意与一方 memberscope.php 不同（baseOf 只取 basename，同名会让 forbiddenBasename 断言失效）。
// 成员名 mdScopeProbe 与全部既有 fixture 不重名；这里只放调用、不放声明，
// 免得给 members 出口再添一条 vendor 声明去动 members-dependency-flagged 的 exactCount。

namespace Acme\VendorStub;

class ZtScopeVendorCaller
{
    public function callHost()
    {
        $v = new \Acme\ReqFilter\ZtScopeHost();
        return $v->mdScopeProbe(9);
    }
}
