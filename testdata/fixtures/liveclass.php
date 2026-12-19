<?php
// fixture：禅道 `module/<mod>/ext/model/class/<ext>.class.php` 的形状（spec §4.1 条 14）＋ N8 让位面。
// 命名纪律见 livemerge.php 头注。
//
// 第一块：有 class 声明、类名 = `<ext>` . ucfirst(`<mod>`)（model.class.php:121 的名字还原），
// 由 model::loadExtension 二跳载入 ⇒ **不参与合并**：在 live 段里它只许出现在
// excluded[](reason=not-merged:ext/model/class) 与 nextHop，绝不能是 declaredIn（§7.2 N1）。
// 它也不是死码——那正是 §4.4 第 2 条对上一轮摘要的更正。
class ZtLvXuanZtLvMerge extends ZtLvMergeModel
{
    public function ztLvTarget($backend = 'xxb')
    {
        return 'real';
    }
}

/**
 * 第二块＝§7.2 N8 的让位面（真仓实例 module/im/model.php:32 `$this->user = new user();`）：
 * 宿主类身体里出现 `$this-><prop> = new …` 文本赋值 ⇒ 运行期 property_exists 转真、
 * __get 不再触发 ⇒ withLive 一律不产出 live 段（判据沿用 R1 §3.2 判据 4/5，不另立一套）。
 * prop 取模块目录名（条 4 小写化）；扁平目录下没有模块目录，所以本块在 cases 面与
 * livemerge.php 同判（都无 live），让位分支本身由 internal/lsp/live_test.go 钉红。
 */
class ZtLvAssignModel extends ZtLvBaseModel
{
    public function ztLvAssignTarget()
    {
        $this->ztlvassign = new stdClass();
        return $this->ztlvassign->ztLvPing();
    }
}
