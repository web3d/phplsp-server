<?php
/**
 * @description iface fixture
 */
interface IfaceFixture
{
    /**
     * Iface method prose.
     */
    public function contract();
}

class IfaceImpl implements IfaceFixture
{
    /**
     * Impl field prose.
     */
    public $implField = '';

    /**
     * Override prose.
     */
    public function contract()
    {
        $this->implField = 'ok';
        return $this->implField;
    }
}
