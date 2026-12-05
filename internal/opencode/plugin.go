package opencode

import _ "embed"

//go:embed plugin/hackbot.js
var pluginSource []byte

// PluginSource returns the embedded gating plugin.
func PluginSource() []byte { return pluginSource }
