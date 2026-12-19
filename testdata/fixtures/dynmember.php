<?php
/**
 * Members and types that exist only in an annotation or only in a factory's
 * `@return`: `@property` fields of a class, and a local variable assigned from
 * a global function call.
 *
 * origins:
 *   2026-09-02 feedback: `stdClass` style temp objects have no member hints at
 *   all (fields are only ever written as `$obj->x = …`, so no declaration-based
 *   index can produce them) — while probing that, hovering `$dto` in
 *   `$dto = makeDto()` reported "类型未能推断" even though `makeDto()` declares
 *   `@return`: resolveAssignmentExpr knew `$this->…`, `new X`, M()/D() and plain
 *   aliases, but not a bare function call, and every later `$dto->member` died
 *   with it. The `@property` cases here are the positive control that the
 *   annotation-driven half already works (it had no case, which is how it got
 *   misread as broken once during this investigation).
 */

/**
 * @property string $code 返回码
 * @property-read int $count 条数
 * @property DynMemberOther $meta 嵌套对象
 */
class DynMemberDto
{
}

class DynMemberOther
{
    public function label()
    {
        return 'x';
    }
}

/** @return DynMemberDto */
function dyn_member_dto()
{
    return new DynMemberDto();
}

/** Declares nothing: the local must stay unknown rather than guess. */
function dyn_member_loose()
{
    return 1;
}

/**
 * A project class whose name doubles as a PHP return-type keyword. `class Void`
 * is legal PHP (only `void` as a type is recent), and the real world ships one —
 * vendor/Yop-Sdk/.../Model/Void.php — so a `@return void` docblock is one
 * class-name lookup away from resolving to this class and inventing a type.
 */
class Void
{
    public $flag = 0;
}

/** @return void */
function dyn_member_void()
{
}

class DynMemberHost
{
    /** The point: the local's type comes from the called function's `@return`. */
    public function assignedFromFunction()
    {
        $dto = dyn_member_dto();
        $got = $dto->code;
        $total = $dto->count;
        return $dto->meta->label();
    }

    /** Control: type from `new`, member from `@property` — the annotation path alone. */
    public function memberOfNewedDto()
    {
        $known = new DynMemberDto();
        return $known->code;
    }

    /** Guard: a builtin call must not lend a class type to its local. */
    public function assignedFromBuiltin()
    {
        $text = strtolower('A');
        return $text;
    }

    /** Guard: an untyped function leaves its local unknown. */
    public function assignedFromUntyped()
    {
        $loose = dyn_member_loose();
        return $loose->count;
    }

    /** Guard: an unknown function name must resolve to nothing. */
    public function assignedFromMissing()
    {
        $ghost = dyn_member_absent();
        return $ghost->count;
    }

    /** Guard: `@return void` names no class, not even the one called `Void` above. */
    public function assignedFromVoidReturn()
    {
        $nothing = dyn_member_void();
        return $nothing;
    }
}
