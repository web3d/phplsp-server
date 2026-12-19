<?php
/**
 * Fixture: the zentao loadModel('<module>') convention, which makes the chain
 * $this->loadModel('x')->... advance to the class xModel even though neither
 * the framework nor the project declares a return type for loadModel().
 *
 * origins:
 *   2026-09-05 the only coverage this had was E2E scenario 13/14, anchored on
 *   a literal call site in module/fsnotify/control.php. Forks that renamed or
 *   dropped that call make the assertion untestable, so the convention is
 *   pinned to a fixture instead of to one checkout.
 */

/**
 * What loadModel('lmarticle') is expected to produce.
 */
class lmarticleModel
{
    /**
     * Persist a new article row.
     */
    public function createArticle($data)
    {
        return $data;
    }

    /**
     * Drop an article row.
     */
    public function dropArticle($articleId)
    {
        return $articleId;
    }
}

/**
 * Caller: loadModel() itself is inherited from the framework control class and
 * deliberately not declared here, so only the convention can type the chain.
 */
class LoadModelCaller
{
    /**
     * Save through the convention.
     */
    public function saveArticle($payload)
    {
        return $this->loadModel('lmarticle')->createArticle($payload);
    }

    /**
     * Member completion right after the convention hop, with no method name
     * to resolve: every candidate must come from lmarticleModel.
     */
    public function removeArticle($articleId)
    {
        return $this->loadModel('lmarticle')->dropArticle($articleId);
    }
}
