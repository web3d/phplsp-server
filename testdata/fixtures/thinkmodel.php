<?php
namespace Think;

/**
 * Minimal stand-in for the framework base model. The table-name convention of
 * the model factory only accepts a class whose ancestry reaches Think\Model,
 * so the fixture set needs this ancestor to be resolvable in-repo.
 */
class Model
{
    /**
     * Build a where clause fragment.
     */
    public function buildWhere($cond)
    {
        return 'where:' . $cond;
    }
}
