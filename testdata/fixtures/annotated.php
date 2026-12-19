<?php
class AnnotFixtureDep
{
    /** @var AnnotFixtureDep */
    public $inner;

    public function tagged()
    {
        return 'ok';
    }
}

$annotDep = unknown_fixture_factory('x'); /** @var AnnotFixtureDep $annotDep */
echo $annotDep->tagged();
echo $annotDep->inner->tagged();

class AnnotEolHost
{
    /**
     * Comment prose ending the line without any tag.
     * @var AnnotFixtureDep $eolProp
     */
    private $eolProp;

    public function read()
    {
        return $this->eolProp;
    }
}
