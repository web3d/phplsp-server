<?php
class SrBase
{
    public function fetchAll($k) { return $this; }
    public function where($c) { return $this; }
}
class SrList
{
    public function first() { return 1; }
}
function srSelf()
{
    $comments = new SrBase();
    $comments = $comments->fetchAll('id');
    return $comments->where('t');
}
function srCycle()
{
    $alpha = $beta->where('a');
    $beta = $alpha->fetchAll('b');
    return $alpha->where('z');
}
