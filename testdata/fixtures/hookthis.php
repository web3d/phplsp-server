<?php

/** @var ThisAnnotFixture $this */

/*
 * Simulates a zentao view/hook snippet: no class in this file, $this is the
 * host controller provided by the including scope; the annotation above
 * injects the host class context for the LSP server.
 */
$this->probeField = 'x';
$this->probeMethod('y');
