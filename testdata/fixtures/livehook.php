<?php
// fixture：禅道**深度 1 合并片段**的形状＝spec §2.2 缺口的本体（module/im/ext/model/xuanxuan.php 同款）。
// 特征：**没有 class 声明**，顶层直接写 `public function`——运行期被 setModelFile/mergeModelExtFiles
// 拼进 `class ext<mod>Model extends <mod>Model`（条 11/12）。
// 本文件**故意不是可独立运行的 PHP**：那正是"它只能作为片段被合并"的结构性证据，
// 也是索引无从把它挂到宿主类上、`$/phpls/members` 的 items 段看不见它的原因。
// 方法体是一行 loadExtension 委托 ⇒ §4.2 nextHop 的可判定依据（条 14）。
// 命名纪律见 livemerge.php 头注；正向命中（该件成为 declaredIn）由 internal/lsp/live_test.go 钉。

public function ztLvTarget($backend = 'xxb')
{
    return $this->loadExtension('ZtLvXuan')->ztLvTarget($backend);
}
