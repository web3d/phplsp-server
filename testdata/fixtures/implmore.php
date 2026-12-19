<?php
/**
 * Fixture: goToImplementation supplements (commit d90f3d4) — the upstream
 * NetBeans superTypes index records `extends` but NOT `implements`, so
 * PhpWorkspace.scanImplementors() must text-scan the implements clauses.
 */
interface SyncIface
{
    public function sync();
}

class SyncBase implements SyncIface
{
    public function sync()
    {
        return true;
    }
}

class SyncLeaf extends SyncBase
{
}
