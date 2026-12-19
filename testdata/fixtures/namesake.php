<?php
/**
 * Fixture: one case-insensitive name shared by a global function and a class.
 *
 * origins:
 *   2026-09-02 feedback: cookie('think_template', $theme, 864000) at ThinkPHP
 *   View.php:239 hinted and jumped to symfony's class Cookie instead of the
 *   ThinkPHP cookie() function — PHP keeps function and class names in
 *   separate namespaces, so only the surrounding syntax tells them apart.
 */

/**
 * Set or read a cookie value.
 */
function cookie($name = '', $value = '', $option = null)
{
    return $value;
}

/**
 * Cookie object value holder.
 */
class Cookie
{
    public $name = '';

    /**
     * Build a cookie instance.
     */
    public static function create($name)
    {
        $c = new self();
        $c->name = $name;
        return $c;
    }

    /**
     * Instance flavour text.
     */
    public function getValue()
    {
        return $this->name;
    }
}

class NamesakeHost
{
    /**
     * A plain call: the function must win over the same-named class.
     */
    public function remember($theme)
    {
        return cookie('think_template', $theme, 864000);
    }

    /**
     * Whitespace between the name and the paren is still a call.
     */
    public function spaced($n)
    {
        return cookie ('think_template', $n);
    }

    /**
     * A constructor is the class, even though a paren follows.
     */
    public function spawn()
    {
        $c = new Cookie();
        return $c->getValue();
    }

    /**
     * A static call is the class; the scope operator is not a call.
     */
    public function build()
    {
        return Cookie::create('a');
    }

    /**
     * Lower-case class name in a static call stays the class.
     */
    public function lowerStatic()
    {
        return cookie::create('b');
    }

    /**
     * A type declaration is the class, no paren follows the name.
     */
    public function save(Cookie $c)
    {
        return $c->getValue();
    }

    /**
     * A builtin function at a call site keeps its function hint.
     */
    public function declaring()
    {
        return array_map('strval', [1, 2]);
    }
}
