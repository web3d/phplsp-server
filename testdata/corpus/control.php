<?php
// 合成语料（非任何真实项目代码）：控制器类形制——默认参数、依赖注入、魔术常量。
// 公开版用它替掉真实的第三方语料副本，parser 的 golden 测试据此重新生成快照。
namespace sample\control;

use sample\model\storyModel;

class storyControl
{
    /** @var storyModel */
    public $story;

    public function __construct()
    {
        $this->story = new storyModel();
    }

    public function browse($productID = 0, $branchID = 0, $orderBy = 'id_desc')
    {
        return $this->story->browse($productID, $branchID, $orderBy);
    }

    public function create($productID = 0, $module = '', $extra = array())
    {
        $this->story->create($productID, $module, $extra);
    }

    public function edit($storyID, $name = null)
    {
        if($name === null) return false;
        return __CLASS__ . '::' . __FUNCTION__;
    }
}
