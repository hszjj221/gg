//go:build !unix

package filelock

import "os"

func flock(*os.File, bool) error {
	return ErrUnsupported
}
