package config

import "testing"

// 目标 API:
//   type Config struct {
//       WorkspaceRoot string
//       UserDir       string
//       RootMarker    string
//       ColdStart     bool
//   }
//   func Load(workspaceRoot string, env map[string]string) *Config
//
// 默认：UserDir="<workspaceRoot>/.phpls-cache", RootMarker="composer.json", ColdStart=true
// 环境变量覆盖（存在即用，不区分大小写视为不同 key）：
//   PHPLS_USERDIR, PHPLS_ROOT_MARKER, PHPLS_COLD_START
// PHPLS_COLD_START 值 "0"/"false"/"FALSE" → false；其它非空值 → true；缺省 → true

func TestDefaults(t *testing.T) {
	c := Load("/path/root", map[string]string{})
	if c.WorkspaceRoot != "/path/root" {
		t.Fatalf("root=%q", c.WorkspaceRoot)
	}
	if c.UserDir != "/path/root/.phpls-cache" {
		t.Fatalf("userdir=%q", c.UserDir)
	}
	if c.RootMarker != "composer.json" {
		t.Fatalf("marker=%q", c.RootMarker)
	}
	if !c.ColdStart {
		t.Fatalf("ColdStart default want true got false")
	}
}

func TestEnvOverrides(t *testing.T) {
	c := Load("/r", map[string]string{
		"PHPLS_USERDIR":     "/custom/dir",
		"PHPLS_ROOT_MARKER": "vendor",
		"PHPLS_COLD_START":  "false",
	})
	if c.UserDir != "/custom/dir" {
		t.Fatalf("userdir=%q", c.UserDir)
	}
	if c.RootMarker != "vendor" {
		t.Fatalf("marker=%q", c.RootMarker)
	}
	if c.ColdStart {
		t.Fatalf("want ColdStart=false got true")
	}
}

func TestColdStartParsing(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"0", false},
		{"false", false},
		{"FALSE", false},
		{"1", true},
		{"true", true},
		{"True", true},
		{"yes", true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			c := Load("/r", map[string]string{"PHPLS_COLD_START": tc.in})
			if c.ColdStart != tc.want {
				t.Errorf("in=%q got=%v want=%v", tc.in, c.ColdStart, tc.want)
			}
		})
	}
}
