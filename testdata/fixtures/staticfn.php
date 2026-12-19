<?php
/**
 * `$var = Class::method()` — the static factory assignment. The type of the
 * variable lives on the method's `@return`, possibly expressed as `self`, or in
 * the method body only, or nowhere.
 *
 * origins:
 *   2026-09-03 feedback: `$pagingObj = PolicyUtil::getPagingObj($totalCount, $p,
 *   $count)` (35 call sites in aqb-service; 2261 of its static methods declare a
 *   class-shaped `@return`) hovered as "类型未能推断" and typeDefinition answered
 *   null. resolveAssignmentExpr had just learned a bare global function call
 *   (10b7839), but `Class::method(` matched nothing at all — and the resolver it
 *   needs (`resolveCallReturn`, which knows `@return`, `self`/`static`/`parent`,
 *   the `__call` rules and the bare-return fallback) was already there, waiting
 *   for a caller that could name the receiver.
 */

class StaticFnLeaf
{
    public $name = 'n';

    public function label()
    {
        return 'x';
    }
}

class StaticFnBase
{
    const MODE = 'mode';

    /** @return StaticFnLeaf */
    public static function make($key)
    {
        return new StaticFnLeaf();
    }

    /** @return self — the receiver, whatever class the call named */
    public static function create()
    {
        return new StaticFnLeaf();
    }

    /** @return array */
    public static function listOf($key)
    {
        return array();
    }

    /** Names nothing: only the body says what comes back. */
    public static function build()
    {
        return new StaticFnLeaf();
    }

    /** Control: the shape inside its own class. */
    public static function own()
    {
        $self = self::make('k');
        return $self->label();
    }
}

class StaticFnChild extends StaticFnBase
{
    /** Control: `parent::` reaches the superclass the same way. */
    public static function viaParent()
    {
        $up = parent::make('k');
        return $up->label();
    }

    /** Control: `static::` with `@return self` keeps the called-through class. */
    public static function viaLateBinding()
    {
        $late = static::create();
        return $late->label();
    }

    /** The point of the file: hover, typeDefinition and completion on this local. */
    public function consume()
    {
        $leaf = StaticFnBase::make('k');
        $named = \StaticFnBase::make('k');
        $bare = StaticFnBase::build();
        $rows = StaticFnBase::listOf('k');
        $none = StaticFnBase::nopeSuchMethod('k');
        $const = StaticFnBase::MODE;
        return $leaf->label();
    }
}
