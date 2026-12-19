<?php
/**
 * Fixture: receiver-chain / magic-dispatch / static-scope / suppression contracts.
 * Positions are located by regress.py via regex markers — do not rename freely.
 *
 * Origins (phpls-netbeans commits without a hermetic case until now):
 *  - 35d65f2 (new Class)-> chain resolution + __call auto-recognition engine
 *  - 0036841 constructor arguments inside (new Class(args))-> receivers
 *  - a5756d5 scoped static member resolution (self:: / static:: / parent::)
 *  - 2ebd6bd inherited constants + string/comment hint guards
 *  - 25e0260 string/comment suppression stays final after namespaced word extension
 */
namespace ZtRegress\Chain;

class Selector
{
    public function where($cond)
    {
        return 'where:' . $cond;
    }
}

class Builder
{
    /** @var Selector */
    public $sel;

    public function select($fields)
    {
        return $this;
    }

    public function from($table)
    {
        return new Selector();
    }
}

class MagicBase
{
    const SHARED = 'shared-const';

    public function baseMethod()
    {
        return 'base';
    }

    public function __call($method, $args)
    {
        if (in_array(strtolower($method), array('getbyname', 'listall'))) {
            return 'magic-row';
        }
        if (strtolower(substr($method, 0, 6)) == 'countb') {
            return 7;
        }
        return null;
    }
}

class MagicChild extends MagicBase
{
    const OWN = 'own-const';

    /** (new Class)-> chain across method returns. */
    public function viaNew()
    {
        return (new Builder())->select('id')->from('t')->where('ok');
    }

    /** (new Class)-> field segment: @var-typed property hop. */
    public function viaFieldSegment()
    {
        return (new Builder())->sel->where('field-seg');
    }

    /** (new Class($args))-> receiver: constructor args must not break detection. */
    public function viaNewArgs($id)
    {
        return (new MagicChild($id))->getByName('a');
    }

    /** prefix family of the __call rules (countb* → int). */
    public function viaMagicPrefix()
    {
        return (new MagicChild())->countByName('a');
    }

    /** inherited const reached through the child name. */
    public function inheritedConst()
    {
        return MagicChild::SHARED;
    }

    public function selfScope()
    {
        return self::OWN . static::SHARED;
    }

    public function parentScope()
    {
        return parent::baseMethod();
    }
}

/** String/comment suppression: the same names must stay hint-less inside them. */
function suppression($seed)
{
    $s = 'Builder and MagicChild::SHARED inside a string';
    // MagicChild::OWN inside a comment line
    return $s . PHP_EOL;
}
