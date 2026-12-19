<?php
// testdata/fixtures/typedref2.php —— 跨文件的同名成员调用（TypedBase/TypedOther 声明在 typedref.php）

class TypedRemote
{
    public function fetch()
    {
        $o = new TypedOther();
        $o->oneBySn('remoteCall');
        $p = typed_resolve_thing();
        $p->oneBySn('remoteViaFn');
    }
}
