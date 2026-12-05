//go:build wasm

package time

// FireTimer triggers the timer callback manually for testing purposes: the browser tests verify the callback logic
// without waiting for the event loop. It exists only in the test build.
func FireTimer(t Timer) {
	if wt, ok := t.(*wasmTimer); ok {
		wt.Fire()
	}
}
