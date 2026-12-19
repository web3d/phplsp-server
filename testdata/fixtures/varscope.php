<?php

/**
 * Fixture: references and rename of a plain local must stay in its own scope.
 *
 * Ground truth (2026-09-03): textDocument/references on the parameter
 * $totalCount of PolicyUtil::getPagingObj() answered 200 locations across 69
 * files -- every same-named local in aqb-service, plus generatePagingObj()'s
 * own parameter in the next method of the same file -- because
 * collectIdentifierRefs() scans the whole index by name and never asks which
 * scope owns an occurrence. The parameter's real scope is 6 lines in 1 file.
 *
 * Not covered on purpose: a closure nested inside a counted function that
 * shadows the name (`function ($amount) { ... }`). The model only exposes
 * top-level functions and methods, so the nested body lies inside the outer
 * block range and its $amount still counts as the outer one. Recorded as a
 * boundary in README rather than asserted here.
 */

class VarScopeCalc
{
    /**
     * $amount occurs 5 times inside this method: the parameter itself and 4 uses.
     * The 6th mention of the name is in another scope and must not answer.
     */
    public function sumItems(array $amount, int $rate)
    {
        $total = $amount[0] * $rate;
        $amount[1] = $total;
        $tail = $amount;
        return [$tail, $total, $amount[2] ?? 0];
    }

    /** Same two names, different method: not the same storage. */
    public function otherMethod()
    {
        $amount = [3, 4];
        $rate = 2;
        return $amount[0] + $rate;
    }

    /**
     * A property declaration is a member name, not a local: the occurrence the
     * loose scan owns, together with the $this-> uses below.
     */
    public $memoKey = 'mk';

    public function touchMemo()
    {
        $this->memoKey = 'other';
        return $this->memoKey;
    }

    /** `global $sharedVar` makes this method see the file-scope variable. */
    public function readGlobalAlias()
    {
        global $sharedVar;
        return $sharedVar + 1;
    }
}

$sharedVar = 7;
$sharedCopy = $sharedVar;

function fn_with_global()
{
    global $sharedVar;
    return $sharedVar * 2;
}

/** Own $sharedVar, no `global`: a different variable that used to answer too. */
function fn_has_local()
{
    $sharedVar = 99;
    return $sharedVar;
}
