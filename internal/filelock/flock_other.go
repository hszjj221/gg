//go:build !unix

package filelock

import "os"

func lockExclusive(*os.File, bool) error {
	return ErrUnsupported
}
