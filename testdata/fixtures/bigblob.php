<?php
/**
 * Fixture: a file-scope local whose other assignment holds a long blob with no
 * semicolon inside it (real shape: We7 install.php:914
 * `$res = array('logo' => 'iVBORw0KGgoAAAANSUhEUg…base64…');`).
 *
 * origins:
 *   2026-09-02 feedback: hovering $res in cngoods-we7-dev/install.php:21 failed with
 *   java.lang.StackOverflowError — the local assignment scan walked that blob with a
 *   lazy loop, and a Java lazy loop recurses once per repetition.
 *
 *   2026-09-02 same scan feeds resolveAssignmentExpr, whose `$this->m(args)` chain
 *   pattern nests quantifiers and recurses at about the same length: $html below.
 *
 *   2026-09-02 the reported hover also proved a scope leak: at file scope the
 *   assignment scan covers the whole file, so tpl_resources_fixture()'s own
 *   `static $res` was reported as the value of the file scope $res.
 *
 * Do not shorten the blobs: the fixture is about the scan cost, not the value
 * (~1.6k characters is enough to overflow the stack with a recursive loop).
 */

$res = fixture_blob_source();
echo $res;

class BigBlobHost
{
    public function render($html)
    {
        return $html;
    }

    public function page()
    {
        $html = $this->render('<!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class="wrap"><!DOCTYPE html><div class=');
        return strlen($html);
    }

    /** Control: the same call with a short argument. */
    public function mini()
    {
        $mini = $this->render('<p>hi</p>');
        return strlen($mini);
    }
}

function fixture_blob_source()
{
    return array();
}

/** The real install.php shape: a function-local with the same name and the blob. */
function tpl_resources_fixture()
{
    static $res = array(
        'logo' => 'iVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11miVBORw0KGgoAAAANSUhEUgAABLQAAAAgCAYAAAD5q11m',
    );
    return $res;
}

$res = 'file scope tail';
echo $res; // tail: the only binding above this use is the tail one
