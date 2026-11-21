//go:build !race

package screen

// raceSlowdown scales the cost limits of the broad hostile-input sweep.
const raceSlowdown = 1
