<?php
/**
 * Consumer side of the fluent-this chain (see fluentthis.php for the ancestor
 * that declares `@return $this` in another file).
 */
namespace Fluent;

class SalesRow extends BaseRow
{
    /**
     * Fetch one field of one row.
     *
     * @return mixed
     */
    public function getField($name, $single = false)
    {
        return $single ? 'v' : ['v'];
    }

    public function run()
    {
        $sm = new SalesRow();
        return $sm->where(['a' => 1])->getField('agency_id', true);
    }
}
