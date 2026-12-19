<?php
/**
 * Call-expression receivers: M('table') / D('Class:table') model factories and the
 * global-function factory `load()->classs('wesession')` (declared `@return` + @method).
 * Contract origin: a5756d5 (model factory typing).
 *
 * origins:
 *   2026-09-02 feedback: cngoods-we7-dev/api.php:14 `load()->classs('wesession')` had no
 *   hover, no definition and no signature — a function call as chain receiver was not a
 *   recognised shape (only $this, $localVar, (new Class) and the M()/D() factories were).
 */
class FixtureOrder extends \Think\Model
{
    /** @var FixtureOrder */
    public $sub;

    /**
     * Format an order name for display.
     */
    public function formatName($raw)
    {
        return strtoupper($raw);
    }

    /** Table-name convention: fixture_order -> FixtureOrder. */
    public function byTable()
    {
        return M('fixture_order')->formatName('a');
    }

    /** Explicit 'Class:table' argument form. */
    public function byClassColonTable()
    {
        return D('FixtureOrder:fixture_order')->formatName('b');
    }

    /** Member inherited from the framework base model. */
    public function inheritedViaTable()
    {
        return M('fixture_order')->buildWhere('id = 1');
    }

    /** Field segment walked between M(...) and the final member. */
    public function fieldSegmentViaTable()
    {
        return M('fixture_order')->sub->formatName('c');
    }
}

/**
 * Stand-in for the We7 kernel loader (framework/class/loader.class.php): the
 * load members are declared as class-level @method entries and dispatched by
 * __call at runtime.
 *
 * @method bool classs($name)
 */
class FixtureLoader
{
    /** @var FixtureBridge */
    public $bridge;

    /** Flag set once the loader has booted. */
    public function ready()
    {
        return true;
    }

    public function __call($type, $params)
    {
        return true;
    }
}

class FixtureBridge
{
    /**
     * Ping a bridge endpoint.
     */
    public function ping($target)
    {
        return $target;
    }
}

/**
 * Singleton factory with a declared return type (the We7 `load()` shape).
 *
 * @return FixtureLoader
 */
function fixture_kernel()
{
    static $loader;
    if (empty($loader)) {
        $loader = new FixtureLoader();
    }
    return $loader;
}

/** Factory with no declared return type: NetBeans infers it from the body. */
function fixture_untyped()
{
    return new FixtureBridge();
}

/** `load()->classs('wesession')`: @method member on a function-call receiver. */
function bootViaKernel()
{
    return fixture_kernel()->classs('wesession');
}

/** Declared function return, ordinary method. */
function readyViaKernel()
{
    return fixture_kernel()->ready();
}

/** Field segment walked between fixture_kernel() and the member. */
function bridgeViaKernel()
{
    return fixture_kernel()->bridge->ping('x');
}

/** No `@return`: the model infers `return new FixtureBridge` from the body. */
function pingViaUntyped()
{
    return fixture_untyped()->ping('y');
}

/** Unknown function: must stay silent rather than invent a receiver. */
function pingViaMissing()
{
    return fixture_nope()->ping('z');
}

class FixtureKernelHost
{
    /** @return FixtureLoader */
    public function kernel()
    {
        return new FixtureLoader();
    }

    /** Control: `$this->kernel()->member` stays a $this chain, never a global call. */
    public function viaMethodCall()
    {
        return $this->kernel()->classs('wesession');
    }
}
