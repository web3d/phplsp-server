<?php
/**
 * Attr unclosed host prose.
 */
class AttrUnclosedHost
{
    /** Attr before broken prose. */
    public function beforeBroken()
    {
        return 'before';
    }

    #[AttrUnclosed('x' public function midBroken()
    {
        return 'mid';
    }

    /** Attr after broken prose. */
    public function afterBroken()
    {
        return 'after';
    }
}
