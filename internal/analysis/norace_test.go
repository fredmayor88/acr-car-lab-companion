//go:build !race

package analysis

// raceDetector: the test binary is built with -race, which makes the JavaScript engine many times slower.
const raceDetector = false
