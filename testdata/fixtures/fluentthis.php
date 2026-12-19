<?php
/**
 * Cross-file fluent chain: the ancestor declares `@return $this`, so a call that
 * passes through it must keep the receiver class for the segments after it.
 *
 * origin: 2026-12-17 feedback — ThinkPHP `$sm->where(...)->getField('agency_id', true)`
 * showed "No results" on `getField`. `where()` is declared in another file with
 * `@return $this`; the chain engine had no `$this` arm in typeToClass, only
 * self/static/parent, so the receiver type collapsed to nil mid-chain.
 * NB parity: PhpWorkspace.java:2392 resolves `$this` back to the receiver.
 */
namespace Fluent;

class Query
{
    /**
     * Constrain the query and stay chainable.
     *
     * @return $this
     */
    public function where($cond, $op = null)
    {
        return $this;
    }
}

class BaseRow extends Query
{
}
