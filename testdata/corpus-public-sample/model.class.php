<?php
// 合成语料：框架基类形制——静态工厂、魔术方法、常量、trait、接口、抽象方法。
namespace sample\framework;

trait singletonTrait
{
    public static function getInstance()
    {
        return new static();
    }
}

interface containerInterface
{
    public function get($id);
}

abstract class baseModel implements containerInterface
{
    use singletonTrait;

    const TABLE_PREFIX = 'sample_';
    protected $table = '';
    public $sqls = array();

    abstract protected function buildQuery();

    public function __construct($name = '')
    {
        $this->table = self::TABLE_PREFIX . $name;
    }

    public function __get($key)
    {
        return isset($this->data[$key]) ? $this->data[$key] : null;
    }

    public function delete($id)
    {
        return $this->buildQuery();
    }

    public function get($id)
    {
        return $id;
    }
}
