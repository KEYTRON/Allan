package tools

import "testing"

func TestSplitToolRef(t *testing.T) {
	cases := map[string][2]string{
		"roblox_studio.get_studio_state":       {"roblox_studio", "get_studio_state"},
		"roblox_studio/get_studio_state":       {"roblox_studio", "get_studio_state"},
		"roblox_studio:get_studio_state":       {"roblox_studio", "get_studio_state"},
		"mcp__roblox_studio__get_studio_state": {"roblox_studio", "get_studio_state"},
		"get_studio_state":                     {"", "get_studio_state"},
	}
	for in, want := range cases {
		s, tool := splitToolRef(in)
		if s != want[0] || tool != want[1] {
			t.Errorf("%s: got %q %q", in, s, tool)
		}
	}
	if !sameServer("kde-system-core", "kde_system_core") || sameServer("blender", "brave") {
		t.Error("sameServer")
	}
}
