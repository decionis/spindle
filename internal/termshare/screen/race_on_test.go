//go:build race

package screen

// raceSlowdown scales the cost limits of the broad hostile-input sweep: the
// race detector makes the emulator about 10 times slower.
const raceSlowdown = 10
