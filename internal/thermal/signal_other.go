//go:build !linux

package thermal

import "os"

const supported = false

// Unreachable: New fails first where there are no sensors.
func suspend(*os.Process) error { return ErrNoSensor }
func resume(*os.Process) error  { return ErrNoSensor }
