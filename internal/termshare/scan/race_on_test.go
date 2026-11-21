//go:build race

package scan

// raceSlowdown scales time limits that include the emulator. The race
// detector makes the emulator about 14 times slower on a laptop, and a shared
// CI runner is slower again: a 2 MiB scan took 21 s there (limit was 20 s).
// The race-mode bound still catches a quadratic blow-up; the real 2 s limit
// is checked without -race.
const raceSlowdown = 30
