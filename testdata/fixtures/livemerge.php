<?php
/**
 * fixture：$/phpls/members 的 withLive 段（docs/spec-impact-exit.md §4.2 B1）的宿主侧形状。
 * 命名纪律（docs/spec-table-usage-sites.md §5.1）：类名/方法名一律带 ZtLv* 专属前缀，
 * 与既有 fixture 零碰撞（fixtureServer 会把本目录全部 php 一起载入，重名即变色）。
 *
 * 复刻的是 module/<mod>/model.php 那一层：宿主模型类 + 它的基类。
 * 基类必须同时给 __get 与 loadModel——R1 §3.2 判据 2 的宿主形状门（禅道 baseObject 系），
 * 少一个 live 段就该整体缺席（Think\Model 有 __get 无 loadModel，正是被这条挡掉的）。
 *
 * 为什么本件只被用来钉"live 段缺席"：withLive 的判定按 **路径结构** 认合并集
 * （spec §4.1 条 8/10 的 module/<mod>/{model.php|ext/model/*.php}），而 testdata/fixtures
 * 是扁平目录（fixtureFiles 只 glob 顶层与 vendor/），造不出那个形状 ⇒
 * 正向命中（overridden-by-ext / not-merged:ext/model/class / hook-* / order-unstable）
 * 全部由 internal/lsp/live_test.go 用带目录形状的 URI 钉住；本件负责 cases 面的
 * "不开开关逐字不变 + 空 host 不猜 + 扁平树不越权给结论"三条。
 */
class ZtLvBaseModel
{
    public $app;

    public function __get($name)
    {
        return $this->app->modelByGuess($name, '');
    }

    public function loadModel($name)
    {
        return true;
    }
}

class ZtLvMergeModel extends ZtLvBaseModel
{
    public $ztLvProp;

    public function ztLvTarget($backend = 'xxb')
    {
        return 'base';
    }
}
