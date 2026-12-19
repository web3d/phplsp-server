<?php
/**
 * @description crlf fixture class
 */
class CrlfFixtureHost
{
    /**
     * Crlf fixture method prose.
     */
    public function crlfDeclared()
    {
        return 'crlf';
    }
}

class CrlfFixtureBase
{
}

class CrlfFixtureChild extends CrlfFixtureBase
{
}

const CRLF_FIXTURE_CONST = 7;

define('CRLF_FIXTURE_DEFINED', 9);

function crlfFixtureFn()
{
    return CRLF_FIXTURE_CONST;
}
