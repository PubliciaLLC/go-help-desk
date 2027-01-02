//go:build race

package server_test

// rpRace is whether the build has the race detector: the route-policy check then
// samples the admin_key:<scope> x session-row cross product (sessionCallers).
const rpRace = true
