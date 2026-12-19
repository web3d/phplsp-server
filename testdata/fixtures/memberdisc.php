<?php
// testdata/fixtures/memberdisc.php —— 包裹括号打断接收者链的最小复现
// 见 docs/spec-agent-protocol-extensions.md §3.6：($v)->m() 今天 definition 返回 null。
// 成员名 mdProbeMember 与所有既有 fixture 全不重名，避免污染其它用例的整词面。

class MDBase
{
    public function mdProbeMember($x) { return 'base'; }
}

class MDChild extends MDBase
{
}

class MDSibling
{
    public function mdProbeMember($x) { return 'sibling'; }
}

class MDConsumer
{
    public function wrapped()
    {
        $v = (new MDBase);
        // 形状 A：变量外有包裹括号（legacy-cms PolicyLogic.php:2152）
        return ($v)->mdProbeMember(1);
    }

    public function doubleWrapped()
    {
        $s = ((new MDBase));
        return (($s))->mdProbeMember(2);
    }

    public function plain()
    {
        $b = new MDBase();
        return $b->mdProbeMember(3);
    }

    public function wrappedSibling()
    {
        $o = new MDSibling;
        return ($o)->mdProbeMember(4);
    }

    public function wrappedChild()
    {
        $c = new MDChild;
        return ($c)->mdProbeMember(5);
    }

    public function notAWrap($x)
    {
        // (new MDBase())->m() 的 `(` 是链首的一部分，不该被当成包裹括号剥掉
        return (new MDBase())->mdProbeMember(6);
    }
}
