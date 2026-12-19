<?php
// testdata/fixtures/scan/scanthis.php —— 扫描态 $this-> 继承成员位点的最小复现
// 见 docs/spec-scan-mode-cases.md §3 与 PANIC-FINDING（2026-12-18）：Job extends Base、
// $this->error() 只在父类声明——扫描态文档（d.f==nil）上 hover/definition/completion/
// signatureHelp 曾经在这同一条 enclosingClassInfo 收口上 SIGSEGV。
// 成员名 scanThis* 前缀全仓唯一，避免污染其它用例的整词面。

class ScanThisBase
{
    /**
     * Scan inherited probe prose.
     *
     * @return string
     */
    public function scanThisProbe($arg)
    {
        return $arg;
    }
}

class ScanThisChild extends ScanThisBase
{
    /**
     * Call site for hover/definition/completion in scan state.
     */
    public function work($in)
    {
        return $this->scanThisProbe($in);
    }
}
