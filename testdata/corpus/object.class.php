<?php
// 合成语料：普通对象类形制——属性 docblock、链式 setter、闭包实参。
namespace sample\framework;

class objectModel
{
    /**
     * @var string
     * @access public
     */
    public $id = 0;

    protected $inheritedClass = '';

    public function __construct($data = null)
    {
        if(!empty($data)) $this->load($data);
    }

    public function load(array $data)
    {
        foreach($data as $key => $value) $this->$key = $value;
        return $this;
    }

    public function create()
    {
        $filter = function ($v) { return $v !== ''; };
        return array_filter(array(), $filter);
    }
}
