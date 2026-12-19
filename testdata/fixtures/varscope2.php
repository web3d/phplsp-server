<?php

/**
 * Second file for the varscope cases: it reuses the same local names on purpose.
 * The workspace-wide scan answered here too, so "no hit from this file" is the
 * cross-file half of the scope guard.
 */
class VarScopeOther
{
    public function run()
    {
        $amount = [1];
        $rate = 2;
        $total = $amount[0] + $rate + $sharedVar ?? 0;
        return $total;
    }
}

$sharedVar = 5;
