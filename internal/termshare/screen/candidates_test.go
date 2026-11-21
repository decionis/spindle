package screen

// candidates lists the emulator adapters the corpus runs against. The
// hinshun/vt10x adapter was evaluated and removed; see design.md.
func candidates() []candidate {
	return []candidate{{name: "charm_x_vt", new: newCharm}}
}
