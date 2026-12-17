package fsutil

import "os"

// In the browser demo there is one process, and its files are in memory.
func flock(*os.File, bool) error { return nil }
func funlock(*os.File) error     { return nil }
