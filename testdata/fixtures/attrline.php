<?php
/**
 * @description attr inline class prose
 */
#[AttrClassMarker('a]b')] class AttrInlineHost
{
    /**
     * Attr inline method prose.
     */
    #[AttrMethodMarker] public function attributedInline()
    {
        return 'inline';
    }

    /**
     * Attr multiline method prose.
     */
    #[AttrOne]
    #[AttrTwo('x')]
    public function attributedMulti()
    {
        return 'multi';
    }

    /** Attr tail method prose. */ #[AttrTail] public function attributedTail()
    {
        return 'tail';
    }

    #[AttrOneLiner] public function oneLiner() { $attrLineDep = new AttrLineDep(); return $attrLineDep->attrTagged(); }
}

class AttrLineDep
{
    public $attrInner;

    public function attrTagged()
    {
        return 'ok';
    }
}

$attrShadow = new AttrLineDep();
# the #[AttrMethodMarker] above is prose: $attrShadow->attrInner stays silent here

function attrRegexHost($attrToken)
{
    return preg_match("/^#[A-Z0]{3,5}[!?]{1}$/", $attrToken);
}
