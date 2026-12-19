<?php
function crlfUseConst()
{
    return CRLF_FIXTURE_CONST;
}

function crlfUseDefined()
{
    return CRLF_FIXTURE_DEFINED;
}

function crlfUseClass()
{
    $c = new CrlfFixtureBase();
    return $c->crlfDeclared();
}
