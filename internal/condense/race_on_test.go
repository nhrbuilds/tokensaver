//go:build race

package condense

// raceFactor loosens wall-clock bounds under the race detector, which slows
// execution several-fold. The bounds still catch hangs and quadratic blowups;
// they only stop being a close timing check in a race build, where the race
// detector is what is being tested.
const raceFactor = 8
