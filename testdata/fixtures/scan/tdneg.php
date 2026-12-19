<?php
// testdata/fixtures/scan/tdneg.php —— typeDefinition SCAN 负控靶（docs/spec-harness-consolidation.md §4）。
// TdGhostUndefined 全仓无定义：typeDefinition 打在 $this->tdGhostProp 上必须空手而归，
// 不许瞎猜落点（例如退化跳属性声明自身或宿主类）。
// 名称带 Td 前缀全仓唯一，主 216 流的 fixtureFiles() 看不见本目录（spec-scan-mode-cases §2.3）。

class TdNegHost
{
    /** @var TdGhostUndefined */
    public $tdGhostProp;

    public function useGhost()
    {
        return $this->tdGhostProp;
    }
}
