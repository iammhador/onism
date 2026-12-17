package cli

import "errors"

var errTextBusy = errors.New("text file busy")

func canWrite(string) error { return nil }

func execProgram(string, []string, []string) error {
	return errors.New("the demo can't start programs")
}
