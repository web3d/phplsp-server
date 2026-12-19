<?php
// testdata/fixtures/memberscope.php —— 请求侧过滤位用例的一方管脚料（docs/spec-request-side-filters.md §5.1）。
// 命名纪律：类名一律 ZtScope*、成员名 mdScopeProbe、串值 scopeDecl/scopeUse 前缀，
// 与既有全部 fixture 的类名/成员名/整词零碰撞（两套 harness 自动载入本目录，重名即变色）。
// 与 vendor/memberscopedep.php 合起来给出恰 3 个 mdScopeProbe 落点：
// 本文件声明（锚点）+ 本文件一方调用 + vendor 依赖域调用，
// 对应 §5.2 的 refs-scope-* 三例：不收窄 exactCount=3、scope=first exactCount=2。

namespace Acme\ReqFilter;

class ZtScopeHost
{
    public function mdScopeProbe($x) { return 'scopeDecl'; }

    public function firstPartyUse()
    {
        $h = new ZtScopeHost();
        return $h->mdScopeProbe(7);
    }
}
