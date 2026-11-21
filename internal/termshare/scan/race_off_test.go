//go:build !race

package scan

// raceSlowdown scales time limits that include the emulator.
const raceSlowdown = 1
