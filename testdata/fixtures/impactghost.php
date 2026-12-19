<?php
// open-only（spec-empty-answer-reasons §2 第六值）的专用靶，**单独成文件**：
// 早先把它追加在 impactcoldecoy.php 末尾，结果它的跨过程消费行以 `open impactcoldecoy.php:NN`
// 混进了 `impact-exit-decoy-other-table-absent` 的 notContains 断言面 ⇒ 一条无关用例翻红。
// 教训：位点类 fixture 的"文件名"本身就是断言锚，复用文件等于共享断言面。
// open-only 的判别靶：本类只有一个"跨过程消费"，没有任何可在本函数内证成的列位点。
// ⇒ `impact {table:"zt_ic_ghost", column:"ic_stat"}` 必须是 `total=0 / openTotal≥1 /
//    emptyReason=open-only`——"本片刻意不判"与"确实没有"（no-match）是两件事，
//    这正是 spec-empty-answer-reasons §2 第六值存在的理由（禅道 story::title 实测 total=0/openTotal=78 同形）。
class ZtIcGhostModel
{
    protected $tableName = 'zt_ic_ghost';

    public function where($cond)
    {
        return $this;
    }

    public function select($cond = null)
    {
        return $this;
    }

    public function ztIcGhostOpen()
    {
        $g = $this->ghostWhere();
        return $this->where($g)->select();
    }

    public function ghostWhere()
    {
        return ['ic_stat' => 51];
    }
}
