//go:build race

package scan

// raceSlowdown scales time limits that include the emulator: the race
// detector makes it about 10 times slower (as in the screen package).
const raceSlowdown = 10
