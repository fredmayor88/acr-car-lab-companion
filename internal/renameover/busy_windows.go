package renameover

import (
	"errors"

	"golang.org/x/sys/windows"
)

// busy tells the errors of a rename that another program's open handle causes.
func busy(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
