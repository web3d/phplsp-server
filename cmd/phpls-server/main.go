package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/web3d/phplsp-server/internal/logx"
	"github.com/web3d/phplsp-server/internal/lsp"
)

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--selftest" {
			if err := selftest(); err != nil {
				fmt.Fprintln(os.Stderr, "selftest FAIL:", err)
				os.Exit(1)
			}
			fmt.Println("phpls-server selftest ok")
			os.Exit(0)
		}
	}

	// 日志走 stderr，绝不污染 stdout（stdout 是 JSON-RPC 帧通道）。
	logger := logx.New(os.Stderr)
	logger.Info("phpls-server starting")

	srv := lsp.NewServer()
	if err := srv.Serve(os.Stdin, os.Stdout); err != nil {
		logger.Error("serve exited", "err", err.Error())
		os.Exit(1)
	}
}

func selftest() error {
	s := lsp.NewServer()
	uri := "file:///selftest.php"
	src := "<?php\nclass A { /** @var int */ public $n; function f(){ $x = $this->n; } }\n"
	s.OpenDocument(uri, []byte(src))
	off := strings.Index(src, "->n") + 3
	md, ok := s.HoverByteOff(uri, off)
	if !ok {
		return fmt.Errorf("hover miss at offset %d", off)
	}
	if !strings.Contains(md, "property") || !strings.Contains(md, "int") {
		return fmt.Errorf("hover content unexpected: %q", md)
	}
	return nil
}
