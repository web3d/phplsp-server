<?php
// testdata/fixtures/typedref.php —— 成员引用的接收者类型过滤 + 惰性位点闸门
// 见 docs/spec-typed-member-refs.md §5.1。行内 marker（m1/m2/…）是断言锚，勿改。

class TypedBase
{
    public function oneBySn(string $sn) { return 'baseDecl'; }
    public function shared() { return 'baseSharedDecl'; }
}

class TypedSub extends TypedBase
{
}

class TypedCaller
{
    /** @var TypedBase */
    private $base;

    public function callSites()
    {
        $b = new TypedBase();
        $b->oneBySn('m1');
        $o = new TypedOther();
        $o->oneBySn('m2');
        $this->base->oneBySn('m3');
        TypedBase::oneBySn('s1');
        TypedOther::oneBySn('s2');
        $u = typed_unknown_factory();
        $u->oneBySn('m4');
        $s = new TypedSub();
        $s->shared('subShared');
        $o2 = new TypedOther();
        $o2->shared('otherShared');
        /*
         * $o3 = new TypedOther();
         * $this->base->oneBySn('deadBlock');
         */
        // $this->base->oneBySn('deadLine');
        /** @var TypedBase $annot */
        $annot = typed_unknown_factory();
        return $annot->shared();
    }
}

class TypedOther
{
    public function oneBySn(string $sn) { return 'otherDecl'; }
    public function shared() { return 'otherSharedDecl'; }
}

function typed_unknown_factory()
{
    return $GLOBALS['typed_unknown'] ?? null;
}

function typed_resolve_thing()
{
    return new TypedBase();
}
