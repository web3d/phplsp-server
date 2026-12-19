<?php
class paBaseObject
{
    public $post;
    public function __get($name) { return $this->app->modelByGuess($name); }
    protected function loadModel($moduleName = '', $appName = '') { return true; }
}
class paModel extends paBaseObject {}
class gitlabModel extends paModel { public function apiGetSinglePipeline($id) { return array(); } }
class teamModel extends paModel { public function listTeams($a) { return array(); } }
class flowModel extends paModel { public function trackFlow($a) { return array(); } }
class weeklyModel extends paModel { public function rollWeekly($a) { return array(); } }
class paCase extends paModel
{
    public function sameFn()
    {
        $this->gitlab = new stdclass();
        return $this->gitlab->apiGetSinglePipeline(1);
    }
    public function siblingSet()
    {
        $this->gitlab = new stdclass();
    }
    public function readSibling()
    {
        return $this->gitlab->apiGetSinglePipeline(2);
    }
    public function __construct()
    {
        $this->team = new stdclass();
    }
    public function readCtorInit()
    {
        return $this->team->listTeams(3);
    }
    public function refSet($obj)
    {
        $this->flow =& $obj;
    }
    public function readFlowRef()
    {
        return $this->flow->trackFlow(4);
    }
    public function closureScope()
    {
        $fn = function () { $this->weekly = new stdclass(); };
        $fn();
        return $this->weekly->rollWeekly(5);
    }
}
