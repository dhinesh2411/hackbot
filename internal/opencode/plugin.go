package opencode

import _ "embed"

//go:embed plugin/hackbot.js
var pluginSource []byte

//go:embed plugin/session_helpers.mjs
var pluginHelpersSource []byte

// PluginSource returns the embedded gating plugin.
func PluginSource() []byte { return pluginSource }

// PluginHelpersSource returns the pure session helpers imported by the plugin.
func PluginHelpersSource() []byte { return pluginHelpersSource }
