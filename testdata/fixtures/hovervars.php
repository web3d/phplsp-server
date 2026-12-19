<?php
/**
 * Fixture: hover contracts for parameters / properties / constants / locals.
 * Positions are located by regress.py via regex markers — do not rename freely.
 *
 * Origins (user-reported regressions, 2026-09):
 *  - reassigned formal param ($levelId) was labelled 局部变量 with a wrong type
 *  - params in the signature line had NO hint (model BlockRange excludes them)
 *  - cursor on the '$' sigil yielded no hint at all
 *  - scalar/array/call-assigned locals showed nothing (only class types known)
 *  - class property DECLARATION was mislabelled 局部变量 by the literal fallback
 *  - class constant declaration name had no hint
 *  - go-to-definition of a plain local (assigned twice, as in Member::login)
 *    jumped to the class of its value instead of the binding assignment
 */
namespace ZtRegress\Vars;

class VarsFixture
{
    const FIX_CONST = 11;

    public $publicProp = 'pub';

    /** @var string $typedProp */
    protected $typedProp = 'tp';

    protected $plainProp = 'plain';

    /** 毛利扣除基数 */
    public function getDeductCost($levelId, $uid = 0)
    {
        // a reassigned formal param must stay "参数", not become "局部变量"
        $levelId = self::FIX_CONST;
        return $levelId + $uid;
    }

    /**
     * @param int $count
     */
    public function typed($count, VarsFixture $obj)
    {
        $str = 'scalar';
        $arr = ['a', 'b'];
        $call = strlen($str);
        $map = [$str => 1];
        return $count + strlen((string) $obj) + $map[0];
    }

    public function inStringSuppress()
    {
        $s = 'inStringMarker VarsFixture';
        return $s;
    }

    /** Member::login shape: the local is rebound inside a branch. */
    public function loginLike($uid)
    {
        $user = $this->makeUser(0);
        if (!$user) {
            $user = $this->makeUser($uid);

            if (!$this->store($user)) {
                return false;
            }
        }
        return $this->touch($user);
    }

    public function makeUser($uid)
    {
        return new VarsFixture();
    }

    public function store($data)
    {
        return true;
    }

    public function touch($data)
    {
        return $data;
    }

    // see VarsFixture in comment marker
}

function topFn($alpha, $beta = 'x')
{
    return $alpha . $beta;
}
