package config

type Config struct {
	WorkspaceRoot string
	UserDir       string
	RootMarker    string
	ColdStart     bool
}

func Load(workspaceRoot string, env map[string]string) *Config {
	c := &Config{
		WorkspaceRoot: workspaceRoot,
		UserDir:       workspaceRoot + "/.phpls-cache",
		RootMarker:    "composer.json",
		ColdStart:     true,
	}
	if v, ok := env["PHPLS_USERDIR"]; ok && v != "" {
		c.UserDir = v
	}
	if v, ok := env["PHPLS_ROOT_MARKER"]; ok && v != "" {
		c.RootMarker = v
	}
	if v, ok := env["PHPLS_COLD_START"]; ok {
		c.ColdStart = !(v == "0" || v == "false" || v == "FALSE")
	}
	return c
}
