package config

import "path/filepath"

// FileName is the name of the configuration file in the data directory.
const FileName = "monitors.conf"

// PathIn returns the configuration file of a data directory.
func PathIn(dir string) string { return filepath.Join(dir, FileName) }
