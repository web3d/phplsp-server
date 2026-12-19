<?php
// 合成语料：全局函数 + 继承链形制（业务模型 extends 框架基类）。
require_once __DIR__ . '/model.class.php';

define('SAMPLE_DEBUG', false);

function sample_slug($text)
{
    return strtolower(trim(preg_replace('/[^A-Za-z0-9]+/', '-', $text), '-'));
}

class storyModel extends \sample\framework\baseModel
{
    protected $table = 'story';

    public function browse($productID = 0, $branchID = 0, $orderBy = 'id_desc')
    {
        $this->load('module');
        return $this->findAll();
    }

    public function create($productID = 0, $module = '', $extra = array())
    {
        return sample_slug($module);
    }

    protected function buildQuery()
    {
        return __DIR__;
    }
}
