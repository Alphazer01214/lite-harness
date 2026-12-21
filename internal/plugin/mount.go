package plugin

import "fmt"

// AutostartPlugins keeps discovery order. Capability declarations never start other plugins.
func AutostartPlugins(discs Discoveries) (ordered []Discovery, warns []string) {
	seen := make(map[string]bool)
	for _, d := range discs.Plugins {
		name := d.Manifest.Name
		switch {
		case name == "":
			warns = append(warns, fmt.Sprintf("skip plugin in %s: empty manifest name", d.Dir))
		case seen[name]:
			warns = append(warns, fmt.Sprintf("skip duplicate plugin %s in %s", name, d.Dir))
		default:
			seen[name] = true
			if d.Manifest.Autostart {
				ordered = append(ordered, d)
			}
		}
	}
	return ordered, warns
}
