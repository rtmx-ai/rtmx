//go:build windows

package broker

func checkLocalDevExecutable(exe string, as *RunAs) error { return nil }
func diagnoseRunnerAccess(path string, as *RunAs) error   { return nil }
