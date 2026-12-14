//go:build !windows && !darwin

package main

// stayAwake does nothing where the program is not packaged.
func stayAwake(string) (func(), error) { return func() {}, nil }
