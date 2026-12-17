package clip

import (
	"errors"
	"syscall/js"
	"time"
)

func init() {
	inBrowser = func(value string, clearAfter time.Duration) error {
		c := js.Global().Get("navigator").Get("clipboard")
		if !c.Truthy() {
			return errors.New("this browser doesn't let the page copy")
		}
		// A browser may refuse (no tap just before): nothing to do about that.
		ignore := js.FuncOf(func(js.Value, []js.Value) any { return nil })
		c.Call("writeText", value).Call("catch", ignore)
		if clearAfter > 0 {
			time.AfterFunc(clearAfter, func() { c.Call("writeText", "").Call("catch", ignore) })
		}
		return nil
	}
}
