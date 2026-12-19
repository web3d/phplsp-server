<?php
// testdata/fixtures/typedref3.php —— legacy-cms §5.3 泄漏形状的最小复现（方法名与 typedref.php 全不重名）
// 见 docs/spec-typed-member-refs.md §5.3 实测：makeSn 的两处兄弟类调用未被判掉。

class T3Base
{
    public function buildSn($uid) { return 'baseSn'; }
}

class T3Sibling extends T3Object
{
    public function buildSn($uid) { return 'siblingSn'; }

    public function useIt()
    {
        // 形状 A：`new X;` 无括号赋值，隔行后调用（legacy-cms AgencyDepartment.php:578→582）
        $model = new T3Sibling;
        return $model->buildSn(1);
    }

    public function useThis()
    {
        // 形状 B：本类 $this-> 调用，且本类自带同名声明（legacy-cms RechargeOrder.php:730）
        return $this->buildSn(2);
    }

    public function useInArray()
    {
        // 形状 C（legacy-cms 两处泄漏的真实形状）：数组键箭头 `'sn' => $x->buildSn(...)`
        $model = new T3Sibling;
        return array_merge([], [
            'sn' => $model->buildSn(4),
            'own' => $this->buildSn(5),
        ]);
    }
}

class T3Object
{
}

class T3Consumer
{
    public function ok()
    {
        $b = new T3Base();
        // `::class` 是魔法常量：成员位点上的 `class` 不该被当成类名去找引用
        return [T3Base::class, $b->buildSn(3)];
    }
}
