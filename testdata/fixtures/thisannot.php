<?php
/** Host class injected into a classless snippet via `@var ThisAnnotFixture $this`. */
class ThisAnnotFixture
{
    /** @var string */
    public $probeField;

    /** Fixture method for @var-$this regression scenarios. */
    public function probeMethod($arg)
    {
        return $arg;
    }
}
