<?php
namespace ZtRegress;

use ZtRegress\Dep\FixtureDep;

class FixtureMain
{
    public function probe(FixtureDep $dep)
    {
        return $dep;
    }
}
